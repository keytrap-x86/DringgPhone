import AppKit
import SwiftUI

/// Settings > General: theme, menu-bar behaviour and the notification status.
struct GeneralPane: View {
    @Bindable var preferences: AppPreferences
    let notifier: CallNotifier?

    static let notificationSettingsURL = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension")!

    var body: some View {
        Form {
            Section("Appearance") {
                Picker("Theme", selection: $preferences.appearance) {
                    ForEach(AppearanceMode.allCases) { Text($0.title).tag($0) }
                }
                .pickerStyle(.segmented)
                .accessibilityLabel("Theme")
            }
            Section("Menu bar") {
                Toggle("Show menu-bar item", isOn: $preferences.showMenuBarItem)
                Toggle("Keep running in the menu bar when the window is closed", isOn: $preferences.keepRunningInMenuBar)
            }
            Section("Notifications") {
                LabeledContent("Status") {
                    Text(notificationStatus).foregroundStyle(.secondary)
                }
                if notifier?.notificationsOff == true {
                    Text("Notifications are off for Dringg Phone. Incoming calls still show in the window. Turn them on in System Settings > Notifications.")
                        .dgText(.caption).foregroundStyle(.secondary)
                    Button("Open System Settings\u{2026}") { NSWorkspace.shared.open(Self.notificationSettingsURL) }
                        .accessibilityLabel("Open notification settings in System Settings")
                }
            }
        }
        .formStyle(.grouped)
        .scrollDisabled(true)
        .frame(width: 480)
        .fixedSize(horizontal: false, vertical: true)
    }

    private var notificationStatus: String {
        switch notifier?.authorization {
        case .authorized: "On"
        case .denied: "Off"
        case .notDetermined: "Not asked yet"
        case .unavailable, nil: "Not available"
        }
    }
}
