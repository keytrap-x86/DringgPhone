import XCTest

/// The import rule of `DringgAppCore` (see apps/apple-shared/README.md): pure logic only, so the iOS UIKit app and the
/// macOS SwiftUI app can both use it. Only Foundation, Observation, os (Logger) and DringgKit may be imported.
/// `DringgAppleServices` may add Apple frameworks that exist on macOS AND iOS, but never a UI framework.
final class ImportRuleTests: XCTestCase {
    private static let packageRoot = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()

    /// (file path relative to the package, imported module) for every import in every Swift file under `Sources/<target>`.
    private func imports(of target: String) throws -> [(file: String, module: String)] {
        let dir = Self.packageRoot.appendingPathComponent("Sources/\(target)")
        let files = try XCTUnwrap(FileManager.default.enumerator(at: dir, includingPropertiesForKeys: nil))
            .compactMap { $0 as? URL }.filter { $0.pathExtension == "swift" }
        XCTAssertFalse(files.isEmpty, "no sources found under \(dir.path)")
        var found: [(String, String)] = []
        for url in files {
            let text = try String(contentsOf: url, encoding: .utf8)
            for line in text.split(separator: "\n", omittingEmptySubsequences: true) {
                let words = line.split(separator: " ").map(String.init).filter { !$0.hasPrefix("@") }
                guard words.first == "import", words.count >= 2 else { continue }
                found.append((url.path.replacingOccurrences(of: Self.packageRoot.path + "/", with: ""),
                              String(words[1].split(separator: ".")[0])))
            }
        }
        return found
    }

    func testCoreImportsOnlyFoundationObservationOsAndDringgKit() throws {
        let allowed: Set<String> = ["Foundation", "Observation", "os", "DringgKit"]
        let bad = try imports(of: "DringgAppCore").filter { !allowed.contains($0.module) }
        XCTAssertTrue(bad.isEmpty, "forbidden imports in DringgAppCore: \(bad.map { "\($0.file): \($0.module)" })")
    }

    func testCoreHasNoPlatformUIOrSystemServiceImports() throws {
        let forbidden: Set<String> = ["AppKit", "UIKit", "SwiftUI", "UserNotifications", "AVFoundation", "CoreAudio",
                                      "Network", "Security", "CoreGraphics", "Cocoa", "ServiceManagement", "CallKit", "PushKit"]
        let bad = try imports(of: "DringgAppCore").filter { forbidden.contains($0.module) }
        XCTAssertTrue(bad.isEmpty, "\(bad.map { "\($0.file): \($0.module)" })")
    }

    func testServicesNeverImportAUIFramework() throws {
        let forbidden: Set<String> = ["AppKit", "UIKit", "SwiftUI", "Cocoa", "CoreAudio", "ServiceManagement"]
        let bad = try imports(of: "DringgAppleServices").filter { forbidden.contains($0.module) }
        XCTAssertTrue(bad.isEmpty, "\(bad.map { "\($0.file): \($0.module)" })")
    }
}
