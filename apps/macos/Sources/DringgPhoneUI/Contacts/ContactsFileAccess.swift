import DringgAppCore
import Foundation

enum ContactsFileAccessError: Error, LocalizedError, Equatable, Sendable {
    case protectedAddressBook

    var errorDescription: String? {
        L("Choose an export file outside the app's contacts data file.")
    }
}

/// Serial disk access on an actor executor, away from the main actor that owns file panels.
actor ContactsFileAccess {
    private static let worker = ContactsFileAccess()

    static func readCSV(at url: URL) async throws -> String {
        try await worker.read(url)
    }

    static func writeCSV(_ text: String, to url: URL, protecting storageURL: URL) async throws {
        try await worker.write(text, to: url, protecting: storageURL)
    }

    private func read(_ url: URL) throws -> String {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        let source = try resolved(url)
        guard try source.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
            throw CocoaError(.fileReadUnknown)
        }
        let handle = try FileHandle(forReadingFrom: source)
        defer { try? handle.close() }
        let bytes = try read(handle, upTo: ContactsCSV.maxImportBytes + 1)
        guard bytes.count <= ContactsCSV.maxImportBytes else { throw ContactsError.tooLarge }
        guard let text = String(data: bytes, encoding: .utf8) else { throw ContactsError.invalidCSV(row: 1) }
        return text
    }

    private func write(_ text: String, to url: URL, protecting storageURL: URL) throws {
        guard text.utf8.count <= ContactsCSV.maxImportBytes else { throw ContactsError.tooLarge }
        let scoped = url.startAccessingSecurityScopedResource()
        let storageScoped = storageURL.startAccessingSecurityScopedResource()
        defer {
            if storageScoped { storageURL.stopAccessingSecurityScopedResource() }
            if scoped { url.stopAccessingSecurityScopedResource() }
        }
        let target = try resolved(url)
        let storage = try resolved(storageURL)
        // Path comparison also protects an address book that has not been created yet.
        guard !(try samePath(target, storage)), !(try sameExistingFile(target, storage)) else {
            throw ContactsFileAccessError.protectedAddressBook
        }
        // A copied/renamed repository file also contains persistent UUIDs and must not be
        // replaced with portable CSV. Read only its small, fixed version header.
        do {
            if try target.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile != true {
                throw CocoaError(.fileWriteUnknown)
            }
            let handle = try FileHandle(forReadingFrom: target)
            defer { try? handle.close() }
            let header = Data(ContactsCSV.storageHeader.utf8)
            if try read(handle, upTo: header.count) == header {
                throw ContactsFileAccessError.protectedAddressBook
            }
        } catch where isMissing(error) {
            // A new export has no existing bytes to inspect.
        }
        // Foundation writes a sibling temporary file and replaces the target only after the
        // complete write succeeds. Resolving links first preserves the selected file identity.
        try Data(text.utf8).write(to: target, options: .atomic)
    }

    private func read(_ handle: FileHandle, upTo limit: Int) throws -> Data {
        var bytes = Data()
        while bytes.count < limit {
            let chunk = try handle.read(upToCount: min(64 * 1024, limit - bytes.count)) ?? Data()
            if chunk.isEmpty { break }
            bytes.append(chunk)
        }
        return bytes
    }

    private func resolved(_ url: URL) throws -> URL {
        guard url.isFileURL else { throw CocoaError(.fileReadUnsupportedScheme) }
        var current = url.standardizedFileURL.resolvingSymlinksInPath()
        // File panels normally resolve Finder aliases. Also handle explicitly supplied aliases,
        // including alias chains, without prompting or mounting another volume.
        for _ in 0..<16 {
            do {
                guard try current.resourceValues(forKeys: [.isAliasFileKey]).isAliasFile == true else { return current }
            } catch where isMissing(error) {
                // Resolve existing ancestors too: a selected export or the protected book
                // may not have been created yet beneath a symlink/alias directory.
                let parent = current.deletingLastPathComponent()
                guard parent != current else { return current }
                return try resolved(parent).appendingPathComponent(current.lastPathComponent)
            }
            current = try URL(resolvingAliasFileAt: current, options: [.withoutUI, .withoutMounting])
                .standardizedFileURL.resolvingSymlinksInPath()
        }
        throw CocoaError(.fileReadCorruptFile)
    }

    private func sameExistingFile(_ first: URL, _ second: URL) throws -> Bool {
        do {
            let a = try FileManager.default.attributesOfItem(atPath: first.path)
            let b = try FileManager.default.attributesOfItem(atPath: second.path)
            guard let aDevice = a[.systemNumber] as? NSNumber, let bDevice = b[.systemNumber] as? NSNumber,
                  let aFile = a[.systemFileNumber] as? NSNumber, let bFile = b[.systemFileNumber] as? NSNumber
            else { throw CocoaError(.fileReadUnknown) }
            // Device + inode catches hard links and different casing on a case-insensitive volume.
            return aDevice == bDevice && aFile == bFile
        } catch where isMissing(error) {
            return false
        }
    }

    private func samePath(_ first: URL, _ second: URL) throws -> Bool {
        if first == second { return true }
        let volume = try first.deletingLastPathComponent().resourceValues(forKeys: [.volumeSupportsCaseSensitiveNamesKey])
        // The protected file may not exist yet, so there may be no inode to compare. APFS
        // normally ignores filename case; consult this volume instead of assuming that policy.
        return volume.volumeSupportsCaseSensitiveNames == false
            && first.path.compare(second.path, options: .caseInsensitive) == .orderedSame
    }

    private func isMissing(_ error: Error) -> Bool {
        guard let cocoa = error as? CocoaError else { return false }
        return cocoa.code == .fileReadNoSuchFile || cocoa.code == .fileNoSuchFile
    }
}
