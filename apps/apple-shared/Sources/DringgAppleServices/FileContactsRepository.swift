import DringgAppCore
import Foundation

/// Actor-owned disk access. Missing files start an empty book; unreadable or malformed files throw and stay intact.
public actor FileContactsRepository: ContactsRepository {
    public let url: URL
    public init(url: URL) { self.url = url }

    public func load() throws -> [Contact] {
        let handle: FileHandle
        do {
            handle = try FileHandle(forReadingFrom: url)
        } catch let error as CocoaError where error.code == .fileNoSuchFile || error.code == .fileReadNoSuchFile {
            // Foundation file APIs can report either missing-file code on first launch.
            return []
        }
        defer { try? handle.close() }
        var bytes = Data()
        while bytes.count <= ContactsCSV.maxStorageBytes {
            let chunk = try handle.read(upToCount: min(64 * 1024, ContactsCSV.maxStorageBytes + 1 - bytes.count)) ?? Data()
            if chunk.isEmpty { break }
            bytes.append(chunk)
        }
        guard bytes.count <= ContactsCSV.maxStorageBytes else { throw ContactsError.tooLarge }
        guard let text = String(data: bytes, encoding: .utf8) else { throw ContactsError.invalidFile }
        return try ContactsCSV.decodeStorage(text)
    }

    public func save(_ contacts: [Contact]) throws {
        try ContactsCSV.validateBook(contacts)
        let directory = url.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let data = Data(ContactsCSV.encodeStorage(contacts).utf8)
        #if os(iOS)
        try data.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        #else
        try data.write(to: url, options: .atomic)
        #endif
        // The containing directory is private even on a platform where a post-write mode change fails.
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
}
