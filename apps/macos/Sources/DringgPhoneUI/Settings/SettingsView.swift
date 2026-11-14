import DringgAppCore
import SwiftUI

/// Root of the `Settings` scene: toolbar-style tabs, one per `SettingsPane`, each sized to its content.
struct SettingsView: View {
    @Bindable var model: SettingsModel
    let store: AppStore
    let preferences: AppPreferences
    let audio: AudioDeviceModel
    let notifier: CallNotifier?

    var body: some View {
        TabView(selection: $model.selected) {
            GeneralPane(preferences: preferences, notifier: notifier, store: store)
                .tabItem { Label(SettingsPane.general.title, systemImage: SettingsPane.general.symbol) }
                .tag(SettingsPane.general)
            AccountsPane(store: store, editRequest: $model.accountToEdit)
                .frame(width: 480)
                .tabItem { Label(SettingsPane.accounts.title, systemImage: SettingsPane.accounts.symbol) }
                .tag(SettingsPane.accounts)
            AudioPane(model: audio)
                .tabItem { Label(SettingsPane.audio.title, systemImage: SettingsPane.audio.symbol) }
                .tag(SettingsPane.audio)
        }
    }
}
