import Foundation

/// Reads `Sources/<target>/Resources/Localizable.xcstrings` of the package this test file lives in, and the Swift sources
/// next to it, to check the String Catalog itself: no key lacks a translation in any language the catalog uses, the
/// format placeholders of a translation match the key, and every key written in code exists in the catalog (and the other
/// way round). Reads the files directly, so it holds without Xcode and on any system language.
public struct CatalogChecks: Sendable {
    public let target: String
    public let sources: URL
    public let catalogURL: URL

    /// `file` is the test file calling (default `#filePath`): `<package>/Tests/<tests>/<file>.swift`.
    public init(target: String, file: StaticString = #filePath) {
        let package = URL(fileURLWithPath: "\(file)").deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        self.target = target
        sources = package.appendingPathComponent("Sources/\(target)")
        catalogURL = sources.appendingPathComponent("Resources/Localizable.xcstrings")
    }

    // MARK: catalog

    public enum CatalogError: Error, LocalizedError, Sendable {
        case invalidCatalog(URL, String)
        case unreadableSourcesDirectory(URL)

        public var errorDescription: String? {
            switch self {
            case let .invalidCatalog(url, reason):
                return "Invalid catalog at \(url.path): \(reason)"
            case let .unreadableSourcesDirectory(url):
                return "Could not enumerate Swift sources under \(url.path)"
            }
        }
    }

    public struct Entry: Sendable {
        /// language -> every text of that translation (one, or one per plural category / substitution)
        public var texts: [String: [String]] = [:]
        public var untranslated: [String: String] = [:]   // language -> reason
        public var hasSubstitutions = false

        public init(
            texts: [String: [String]] = [:],
            untranslated: [String: String] = [:],
            hasSubstitutions: Bool = false
        ) {
            self.texts = texts
            self.untranslated = untranslated
            self.hasSubstitutions = hasSubstitutions
        }
    }

    public func load() throws -> (source: String, entries: [String: Entry]) {
        let data = try Data(contentsOf: catalogURL)
        guard let root = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw CatalogError.invalidCatalog(catalogURL, "root JSON value is not an object")
        }
        guard let source = root["sourceLanguage"] as? String else {
            throw CatalogError.invalidCatalog(catalogURL, "missing string 'sourceLanguage'")
        }
        guard let strings = root["strings"] as? [String: Any] else {
            throw CatalogError.invalidCatalog(catalogURL, "missing object 'strings'")
        }
        var entries: [String: Entry] = [:]
        for (key, raw) in strings {
            var e = Entry()
            let locs = (raw as? [String: Any])?["localizations"] as? [String: Any] ?? [:]
            for (lang, l) in locs {
                guard let l = l as? [String: Any] else { continue }
                func unit(_ u: Any?) {
                    guard let u = u as? [String: Any] else { return }
                    let state = u["state"] as? String ?? "translated"
                    let value = u["value"] as? String ?? ""
                    if state != "translated" { e.untranslated[lang] = "state \(state)" }
                    if value.isEmpty { e.untranslated[lang] = "empty" }
                    e.texts[lang, default: []].append(value)
                }
                unit(l["stringUnit"])
                if let plural = (l["variations"] as? [String: Any])?["plural"] as? [String: Any] {
                    for (_, v) in plural { unit((v as? [String: Any])?["stringUnit"]) }
                }
                if let subs = l["substitutions"] as? [String: Any] {
                    e.hasSubstitutions = true
                    for (_, s) in subs {
                        let plural = ((s as? [String: Any])?["variations"] as? [String: Any])?["plural"] as? [String: Any] ?? [:]
                        for (_, v) in plural { unit((v as? [String: Any])?["stringUnit"]) }
                    }
                }
            }
            entries[key] = e
        }
        return (source, entries)
    }

    /// The languages the catalog translates into (every language that appears on any key, except the source language).
    public func languages(_ c: (source: String, entries: [String: Entry])) -> Set<String> {
        Set(c.entries.values.flatMap { $0.texts.keys }).subtracting([c.source])
    }

    public func translationProblems(minimumLanguages: Set<String> = ["fr"]) throws -> [String] {
        let c = try load()
        var problems: [String] = []
        if c.entries.isEmpty {
            problems.append("empty catalog")
        }
        let langs = languages(c)
        let missingLanguages = minimumLanguages.subtracting(langs)
        if !missingLanguages.isEmpty {
            problems.append("catalog lacks \(missingLanguages)")
        }
        for (key, e) in c.entries.sorted(by: { $0.key < $1.key }) {
            for lang in langs.sorted() {
                guard let texts = e.texts[lang] else { problems.append("[\(lang)] missing: \(key)"); continue }
                if let why = e.untranslated[lang] { problems.append("[\(lang)] \(why): \(key)"); continue }
                if e.hasSubstitutions { continue }
                let want = Self.placeholderTypes(key)
                for t in texts {
                    let got = Self.placeholderTypes(t)
                    // A plural form may leave the number out ("Un appel"); otherwise the placeholders must be the key's.
                    let ok = texts.count > 1 ? Set(got).isSubset(of: Set(want)) : got == want
                    if !ok { problems.append("[\(lang)] placeholders \(got) differ from \(want): \(key)") }
                }
            }
        }
        return problems
    }

    /// `%@`, `%lld`, `%1$@` ... as sorted type letters ("%%" is not a placeholder).
    public static func placeholderTypes(_ s: String) -> [String] {
        let re = try! NSRegularExpression(pattern: "%(?:\\d+\\$)?(?:l{0,2})([@dDuUxXfFeEgGcCsSpaA])")
        let ns = s.replacingOccurrences(of: "%%", with: "") as NSString
        return re.matches(in: ns as String, range: NSRange(location: 0, length: ns.length)).map { m in
            let t = ns.substring(with: m.range(at: 1))
            return "dDuUxX".contains(t) ? "int" : ("@s".contains(t) ? "obj" : "float")
        }.sorted()
    }

    // MARK: code

    /// Call prefixes whose first string-literal argument is a catalog key. `L(` everywhere; a target may add its own.
    public func keysInCode(prefixes: [String] = ["L("]) throws -> [String: String] {
        var found: [String: String] = [:]   // key -> first "file:line"
        guard let enumerator = FileManager.default.enumerator(at: sources, includingPropertiesForKeys: nil) else {
            throw CatalogError.unreadableSourcesDirectory(sources)
        }
        let files = enumerator.compactMap { $0 as? URL }.filter { $0.pathExtension == "swift" }
        for url in files {
            let text = try String(contentsOf: url, encoding: .utf8)
            let chars = Array(text)
            var lineStarts = [0]
            for (i, c) in chars.enumerated() where c == "\n" { lineStarts.append(i + 1) }
            for prefix in prefixes {
                let p = Array(prefix)
                var i = 0
                while i + p.count <= chars.count {
                    guard Array(chars[i..<i + p.count]) == p else { i += 1; continue }
                    // whole identifier only (not `Label(`)
                    if i > 0, chars[i - 1].isLetter || chars[i - 1].isNumber || chars[i - 1] == "_" { i += 1; continue }
                    // skip comment lines
                    let ls = lineStarts.last(where: { $0 <= i }) ?? 0
                    let head = String(chars[ls..<i]).trimmingCharacters(in: .whitespaces)
                    if head.hasPrefix("//") { i += 1; continue }
                    var j = i + p.count
                    // the first literal(s) of this argument (a ternary gives two), up to the first top-level comma or `)`
                    var depth = 0
                    while j < chars.count {
                        let c = chars[j]
                        if c == "\"" {
                            let (lit, end) = Self.literal(chars, j)
                            let line = lineStarts.firstIndex(where: { $0 > j }).map { $0 } ?? lineStarts.count
                            found[Self.canonical(lit)] = found[Self.canonical(lit)] ?? "\(url.lastPathComponent):\(line)"
                            j = end; continue
                        }
                        if "([{".contains(c) { depth += 1 }
                        else if ")]}".contains(c) { if depth == 0 { break }; depth -= 1 }
                        else if c == ",", depth == 0 { break }
                        else if c == "\n", prefix != "L(" { break }
                        j += 1
                    }
                    i = j
                }
            }
        }
        return found
    }

    /// The text of the string literal starting at `chars[start] == "\""` with every interpolation as "\u{0}"; returns the index after it.
    private static func literal(_ chars: [Character], _ start: Int) -> (String, Int) {
        var i = start + 1
        var out = ""
        while i < chars.count {
            let c = chars[i]
            if c == "\\", i + 1 < chars.count {
                if chars[i + 1] == "(" {
                    var depth = 1
                    var j = i + 2
                    while j < chars.count, depth > 0 {
                        if chars[j] == "(" { depth += 1 } else if chars[j] == ")" { depth -= 1 }
                        else if chars[j] == "\"" { j = literal(chars, j).1; continue }
                        j += 1
                    }
                    out.append("\u{0}"); i = j; continue
                }
                if chars[i + 1] == "u", i + 2 < chars.count, chars[i + 2] == "{" {
                    var j = i + 3, hex = ""
                    while j < chars.count, chars[j] != "}" { hex.append(chars[j]); j += 1 }
                    if let v = UInt32(hex, radix: 16), let s = Unicode.Scalar(v) { out.unicodeScalars.append(s) }
                    i = j + 1; continue
                }
                switch chars[i + 1] {
                case "n": out.append("\n")
                case "t": out.append("\t")
                default: out.append(chars[i + 1])
                }
                i += 2; continue
            }
            if c == "\"" { return (out, i + 1) }
            out.append(c); i += 1
        }
        return (out, i)
    }

    /// A catalog key with every placeholder replaced by one marker, so `\(n)` in code and `%lld` in the catalog compare equal.
    public static func canonical(_ key: String) -> String {
        let re = try! NSRegularExpression(pattern: "%(?:\\d+\\$)?(?:l{0,2})[@dDuUxXfFeEgGcCsSpaA]")
        return re.stringByReplacingMatches(in: key, range: NSRange(location: 0, length: (key as NSString).length), withTemplate: "\u{0}")
    }

    public func keyProblems(prefixes: [String] = ["L("], ignoring: Set<String> = []) throws -> [String] {
        let catalog = try load().entries
        let inCatalog = Dictionary(catalog.keys.map { (Self.canonical($0), $0) }, uniquingKeysWith: { a, _ in a })
        let inCode = try keysInCode(prefixes: prefixes).filter { !ignoring.contains($0.key) }
        var problems: [String] = []
        let notInCatalog = inCode.filter { inCatalog[$0.key] == nil }.map { "\($0.value): \($0.key.replacingOccurrences(of: "\u{0}", with: "%"))" }.sorted()
        if !notInCatalog.isEmpty {
            problems.append("used in code, missing from the catalog:\n" + notInCatalog.joined(separator: "\n"))
        }
        let unused = inCatalog.filter { inCode[$0.key] == nil }.map(\.value).sorted()
        if !unused.isEmpty {
            problems.append("in the catalog, never used in code:\n" + unused.joined(separator: "\n"))
        }
        return problems
    }
}
