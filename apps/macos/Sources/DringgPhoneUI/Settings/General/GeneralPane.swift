import AppKit
import DringgAppCore
import SwiftUI

/// Settings > General: theme, menu-bar behaviour and the notification status.
struct GeneralPane: View {
    @Bindable var preferences: AppPreferences
    let notifier: CallNotifier?
    let store: AppStore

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
            Section("Data") {
                LabeledContent("Database") { Text(Self.databaseStatus(store.persistence)).foregroundStyle(.secondary) }
                ForEach(store.storageIssues) { issue in storageIssueView(issue) }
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

    /// Saved accounts and call history live in the core database; this says whether it is in use.
    static func databaseStatus(_ p: PersistenceStatus) -> String {
        switch p {
        case .unknown: "Starting\u{2026}"
        case .disabled: "Off (not configured)"
        case .enabled: "On"
        case .unavailable: "Could not be opened"
        }
    }

    @ViewBuilder private func storageIssueView(_ issue: AccountStorageIssue) -> some View {
        VStack(alignment: .leading, spacing: DGSpace.s1) {
            Label(issue.title, systemImage: "exclamationmark.triangle.fill").dgText(.label).foregroundStyle(Color.dg.stateError)
            Text(issue.detail).dgText(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if let path = issue.path {
                Text(path).dgText(.caption).foregroundStyle(.secondary).textSelection(.enabled).lineLimit(2).truncationMode(.middle)
                Button("Reveal in Finder") { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: path)]) }
                    .accessibilityLabel("Reveal \(URL(fileURLWithPath: path).lastPathComponent) in Finder")
            }
        }
        .accessibilityElement(children: .contain)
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
