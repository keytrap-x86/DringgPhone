import AppKit
import DringgAppCore
import DringgKit
import SwiftUI

/// Account status area (top), incoming-call banners, main content for the selected tab, bottom navigation,
/// status bar. Only sections that exist are shown.
struct RootView: View {
    let store: AppStore
    let navigation: AppNavigation
    let audio: AudioDeviceModel
    let history: HistoryModel
    let contacts: ContactsModel
    let contactPresence: ContactPresenceModel
    let contactsURL: URL
    let windows: WindowPresenter?
    @Environment(\.openWindow) private var openWindow
    @Environment(\.openSettings) private var openSettings
    @Environment(\.scenePhase) private var scenePhase
    @State private var dialModel: DialPadModel

    init(store: AppStore, navigation: AppNavigation, audio: AudioDeviceModel, history: HistoryModel, dial: DialPadModel,
         contacts: ContactsModel, contactPresence: ContactPresenceModel, contactsURL: URL, windows: WindowPresenter?) {
        self.store = store; self.navigation = navigation
        self.audio = audio; self.history = history; self.windows = windows
        self.contacts = contacts; self.contactPresence = contactPresence; self.contactsURL = contactsURL
        _dialModel = State(initialValue: dial)
    }

    var body: some View {
        let incoming = store.state.callList.filter { $0.state == .incoming }
        VStack(spacing: 0) {
            AccountStatusArea(store: store, navigation: navigation)
            if let profile = dialModel.effectiveProfile ?? store.state.profiles.first {
                MasterDeviceNoticeView(accountTitle: store.state.profiles.count > 1 ? profile.settings.title : nil, notice: store.hostedGateway.masterNotice(for: profile.id),
                                       receiveHere: { Task { await store.hostedGateway.setMasterPreference(.thisDevice, for: profile.id) } },
                                       useAutomatic: { Task { await store.hostedGateway.setMasterPreference(.automatic, for: profile.id) } })
                    .padding(.horizontal, DGSpace.s4)
                    .background(Color.dg.surface)
            }
            Divider().overlay(Color.dg.borderSubtle)
            if let error = store.lastError { ErrorBanner(error: error) { store.dismissError() } }
            // The Calls tab lists incoming (call-waiting) calls itself, with Answer and Decline.
            ForEach(navigation.tab == .calls ? [] : incoming) { c in
                IncomingCallBanner(call: c, accountTitle: store.accountTitle(for: c), store: store)
                    .padding(.horizontal, DGSpace.s4).padding(.top, DGSpace.s3)
            }
            Group {
                switch navigation.tab {
                case .dial: DialView(store: store, model: dialModel, navigation: navigation)
                case .calls: CallsView(store: store, audio: audio, contacts: contacts)
                case .history: HistoryView(store: store, model: history)
                case .contacts: ContactsView(store: store, model: contacts, presence: contactPresence,
                                             dial: dialModel, navigation: navigation, storageURL: contactsURL)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            Divider().overlay(Color.dg.borderSubtle)
            BottomNavigation(navigation: navigation, liveCalls: store.state.calls.values.filter { !$0.isEnded }.count)
            Divider().overlay(Color.dg.borderSubtle)
            StatusBar(store: store)
        }
        .background(Color.dg.bg)
        .foregroundStyle(Color.dg.text)
        // Digits, * and # send DTMF to the focused call when no text field has focus (spec section 11).
        .focusable().focusEffectDisabled()
        .onKeyPress(characters: CharacterSet(charactersIn: "0123456789*#")) { press in
            guard CallToneKeyInput.permitsTones(press.modifiers), navigation.tab != .contacts, let call = store.dtmfTarget,
                  !(navigation.tab == .dial && dialModel.padMode == .dial) else { return .ignored }
            Task { await store.sendDTMF(press.characters, for: call) }
            return .handled
        }
        .onChange(of: incoming.map(\.id)) { old, new in
            guard new.count > old.count, let c = incoming.last else { return }
            NSAccessibility.post(element: NSApp as Any, notification: .announcementRequested,
                                 userInfo: [.announcement: L("Incoming call from \(RemoteParty.name(from: c.remoteURI))"),
                                            .priority: NSAccessibilityPriorityLevel.high.rawValue])
        }
        .task { await store.start() }
        .onAppear {
            contactPresence.setSuspended(scenePhase != .active)
            history.onCallPlaced = { navigation.tab = .calls }
            windows?.openMainWindow = { openWindow(id: "main") }
            SettingsModel.registeredOpenAction = { openSettings() }
            acknowledgeMissedCalls()
        }
        .onChange(of: scenePhase) { _, phase in contactPresence.setSuspended(phase != .active) }
        .onDisappear { contactPresence.setSuspended(true) }
        .onChange(of: navigation.tab) { _, _ in acknowledgeMissedCalls() }
        .onChange(of: store.state.missedCalls.count) { _, _ in acknowledgeMissedCalls() }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            acknowledgeMissedCalls()
            audio.refreshMicrophone()   // the user may have changed it in System Settings
        }
    }

    /// Missed calls count as seen once the Calls tab is on screen in the active window (clears the dock badge).
    private func acknowledgeMissedCalls() {
        guard navigation.tab == .calls, NSApp.isActive,
              let window = windows?.mainWindow, window.isVisible, window.isKeyWindow else { return }
        store.clearMissedCalls()
    }

}

struct BottomNavigation: View {
    let navigation: AppNavigation
    let liveCalls: Int

    var body: some View {
        HStack(spacing: 0) {
            ForEach(Array(AppTab.allCases.enumerated()), id: \.element) { _, tab in
                let selected = navigation.tab == tab
                Button { if tab == .calls { navigation.showCalls() } else { navigation.tab = tab } } label: {
                    VStack(spacing: 2) {
                        Image(systemName: tab.symbol).font(.system(size: 15))
                        Text(tab == .calls && liveCalls > 0 ? L("Calls (\(liveCalls))") : tab.title).dgText(.caption)
                    }
                    .foregroundStyle(selected ? Color.dg.accent : Color.dg.textSecondary)
                    .frame(maxWidth: .infinity, minHeight: DGSize.bottomNav)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(tab.title)
                .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
            }
            Button { navigation.showSettings() } label: {
                Image(systemName: "gearshape").font(.system(size: 15))
                    .foregroundStyle(Color.dg.textSecondary)
                    .frame(width: DGSize.bottomNav, height: DGSize.bottomNav)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L("Settings"))
            .help(L("Settings (\u{2318},)"))
        }
        .background(Color.dg.surface)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(L("Sections"))
    }
}

/// Secondary text under an account's status pill with its actions (see `RegistrationNotice`).
struct RegistrationNoticeView: View {
    let notice: RegistrationNotice
    let onEdit: () -> Void
    let onTryAgain: () -> Void

    var body: some View {
        HStack(spacing: DGSpace.s2) {
            Text(notice.text).dgText(.caption)
                .foregroundStyle(notice.kind == .rejected ? Color.dg.stateError : Color.dg.textSecondary)
                .lineLimit(2).fixedSize(horizontal: false, vertical: true)
            if notice.actions.contains(.edit) { Button(L("Edit\u{2026}"), action: onEdit).buttonStyle(.dg(.tertiary)) }
            if notice.actions.contains(.tryAgain) { Button(L("Try again"), action: onTryAgain).buttonStyle(.dg(.tertiary)) }
        }
        .accessibilityElement(children: .contain)
    }
}

struct AccountStatusArea: View {
    let store: AppStore
    let navigation: AppNavigation

    var body: some View {
        let accounts = store.state.accountList
        let network = store.state.network
        HStack(alignment: .top, spacing: DGSpace.s2) {
            if accounts.isEmpty {
                Text(L("No accounts")).dgText(.body).foregroundStyle(Color.dg.textSecondary)
            } else {
                ForEach(accounts) { a in
                    VStack(alignment: .leading, spacing: 0) {
                        Text(a.config?.title ?? L("Account \(Int(a.id.rawValue))")).dgText(.caption)
                            .foregroundStyle(Color.dg.textSecondary).lineLimit(1)
                        AccountStatusPill(state: a.registration, sipStatus: a.lastSIPStatus, reason: a.lastReason, network: network)
                        if let notice = RegistrationNotice.make(state: a.registration, sipStatus: a.lastSIPStatus,
                                                                reason: a.lastReason, network: network) {
                            RegistrationNoticeView(notice: notice,
                                                   onEdit: { edit(a) },
                                                   onTryAgain: { Task { await store.setRegistered(true, for: a.id) } })
                        }
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, DGSpace.s4)
        .frame(minHeight: DGSize.topBar)
        .background(Color.dg.surface)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(L("Accounts"))
    }

    private func edit(_ a: AccountState) {
        if let p = store.state.profiles.first(where: { $0.engineID == a.id }) { navigation.editAccount(p.id) }
        else { navigation.showSettings(.accounts) }
    }
}

struct ErrorBanner: View {
    let error: PresentableError
    let dismiss: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: DGSpace.s2) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.dg.stateError)
            VStack(alignment: .leading, spacing: DGSpace.s1) {
                Text(error.title).dgText(.title).foregroundStyle(Color.dg.stateError)
                Text(error.detail).dgText(.body).foregroundStyle(Color.dg.text)
            }
            Spacer(minLength: 0)
            Button(L("Dismiss"), action: dismiss).buttonStyle(.dg(.tertiary))
        }
        .padding(DGSpace.s3)
        .dgElevation(.e2)
        .padding(.horizontal, DGSpace.s4)
        .padding(.top, DGSpace.s4)
        .accessibilityElement(children: .combine)
    }
}

struct StatusBar: View {
    let store: AppStore

    var body: some View {
        let p = presentation
        HStack(spacing: DGSpace.s2) {
            CallStateBadge(presentation: p)
            Spacer(minLength: 0)
            Text(summary).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
        }
        .padding(.horizontal, DGSpace.s4)
        .frame(height: DGSize.row)
        .background(Color.dg.surface)
        .accessibilityElement(children: .contain)
    }

    private var summary: String {
        let a = store.state.accounts.count, c = store.state.calls.values.filter { !$0.isEnded }.count
        return L("\(a) accounts, \(c) calls")
    }

    private var presentation: StatePresentation {
        if store.engineStatus == .running, store.state.network == .offline {
            return StatePresentation(color: DGColor.stateWarn, icon: .symbol("wifi.slash"), text: RegistrationNotice.offlineText, detail: nil)
        }
        return switch store.engineStatus {
        case .starting: .init(color: DGColor.stateWarn, icon: .spinner, text: L("Engine starting\u{2026}"), detail: nil)
        case .running: .init(color: DGColor.stateOk, icon: .symbol("checkmark.circle.fill"), text: L("Engine ready"), detail: nil)
        case .failed(let e): .init(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"),
                                   text: L("Engine failed"), detail: e.detail)
        case .stopped: .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: L("Engine stopped"), detail: nil)
        }
    }
}
