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
            Section(L("Appearance")) {
                Picker(L("Theme"), selection: $preferences.appearance) {
                    ForEach(AppearanceMode.allCases) { Text($0.title).tag($0) }
                }
                .pickerStyle(.segmented)
                .accessibilityLabel(L("Theme"))
            }
            Section(L("Menu bar")) {
                Toggle(L("Show menu-bar item"), isOn: $preferences.showMenuBarItem)
                Toggle(L("Keep running in the menu bar when the window is closed"), isOn: $preferences.keepRunningInMenuBar)
            }
            Section(L("Data")) {
                LabeledContent(L("Database")) { Text(Self.databaseStatus(store.persistence)).foregroundStyle(.secondary) }
                ForEach(store.storageIssues) { issue in storageIssueView(issue) }
            }
            Section(L("Notifications")) {
                LabeledContent(L("Status")) {
                    Text(notificationStatus).foregroundStyle(.secondary)
                }
                if notifier?.notificationsOff == true {
                    Text(L("Notifications are off for Dringg Phone. Incoming calls still show in the window. Turn them on in System Settings > Notifications."))
                        .dgText(.caption).foregroundStyle(.secondary)
                    Button(L("Open System Settings\u{2026}")) { NSWorkspace.shared.open(Self.notificationSettingsURL) }
                        .accessibilityLabel(L("Open notification settings in System Settings"))
                }
            }
            Section {
                // Use the app delegate's normal quit path: confirm live calls, then await engine shutdown.
                Button(L("Quit Dringg Phone")) { NSApp.terminate(nil) }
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
        case .unknown: L("Starting\u{2026}")
        case .disabled: L("Off (not configured)")
        case .enabled: L("On")
        case .unavailable: L("Could not be opened")
        }
    }

    @ViewBuilder private func storageIssueView(_ issue: AccountStorageIssue) -> some View {
        VStack(alignment: .leading, spacing: DGSpace.s1) {
            Label(issue.title, systemImage: "exclamationmark.triangle.fill").dgText(.label).foregroundStyle(Color.dg.stateError)
            Text(issue.detail).dgText(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if let path = issue.path {
                Text(path).dgText(.caption).foregroundStyle(.secondary).textSelection(.enabled).lineLimit(2).truncationMode(.middle)
                Button(L("Reveal in Finder")) { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: path)]) }
                    .accessibilityLabel(L("Reveal \(URL(fileURLWithPath: path).lastPathComponent) in Finder"))
            }
        }
        .accessibilityElement(children: .contain)
    }

    private var notificationStatus: String {
        switch notifier?.authorization {
        case .authorized: L("On")
        case .denied: L("Off")
        case .notDetermined: L("Not asked yet")
        case .unavailable, nil: L("Not available")
        }
    }
}
