import AppKit
import os

/// The user's theme choice. `system` follows macOS. Stored as the raw value; anything unknown reads as `system`.
public enum AppearanceMode: String, CaseIterable, Sendable, Identifiable {
    case system, light, dark
    public var id: String { rawValue }

    public var title: String {
        switch self { case .system: "System"; case .light: "Light"; case .dark: "Dark" }
    }

    /// The appearance to force app-wide; nil lets the system decide.
    public var appearanceName: NSAppearance.Name? {
        switch self { case .system: nil; case .light: .aqua; case .dark: .darkAqua }
    }

    public init(stored: String?) {
        self = stored.flatMap(AppearanceMode.init(rawValue:)) ?? .system
    }
}

/// Something whose appearance can be forced; `NSApplication` in the app, a fake in tests.
@MainActor
public protocol AppearanceTarget: AnyObject {
    func setAppearance(named name: NSAppearance.Name?)
}

extension NSApplication: AppearanceTarget {
    public func setAppearance(named name: NSAppearance.Name?) {
        // `NSApp.appearance` is inherited by every window, sheet, menu and status-item menu; nil follows the system.
        appearance = name.flatMap { NSAppearance(named: $0) }
    }
}

/// Applies the preference to the target, once at launch and again on every change.
@MainActor
public final class AppearanceApplier {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "appearance")
    private let target: any AppearanceTarget
    private let preferences: AppPreferences
    private(set) var applied: AppearanceMode?

    public init(target: any AppearanceTarget, preferences: AppPreferences) {
        self.target = target; self.preferences = preferences
    }

    /// Applies the stored mode now and keeps following the preference.
    public func start() {
        apply(preferences.appearance)
        track()
    }

    func apply(_ mode: AppearanceMode) {
        target.setAppearance(named: mode.appearanceName)
        applied = mode
        Self.log.info("appearance applied: \(mode.rawValue, privacy: .public)")
    }

    private func track() {
        withObservationTracking { _ = preferences.appearance } onChange: { [weak self] in
            Task { @MainActor [weak self] in
                guard let self else { return }
                apply(preferences.appearance)
                track()
            }
        }
    }
}
