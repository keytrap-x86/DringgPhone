import Foundation

/// The user's theme choice. `system` follows the OS. Stored as the raw value; anything unknown reads as `system`.
public enum AppearanceMode: String, CaseIterable, Sendable, Identifiable {
    case system, light, dark
    public var id: String { rawValue }

    public var title: String {
        switch self { case .system: "System"; case .light: "Light"; case .dark: "Dark" }
    }

    public init(stored: String?) {
        self = stored.flatMap(AppearanceMode.init(rawValue:)) ?? .system
    }
}
