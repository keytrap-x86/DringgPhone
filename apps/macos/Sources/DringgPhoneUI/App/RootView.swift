import DringgKit
import SwiftUI

/// Account status area (top), main content, status bar (bottom). Only shows what the store holds today.
struct RootView: View {
    let store: AppStore

    var body: some View {
        VStack(spacing: 0) {
            AccountStatusArea(accounts: store.state.accountList)
            Divider().overlay(Color.dg.borderSubtle)
            MainContent(store: store)
            Divider().overlay(Color.dg.borderSubtle)
            StatusBar(store: store)
        }
        .background(Color.dg.bg)
        .foregroundStyle(Color.dg.text)
        .task { await store.start() }
    }
}

struct AccountStatusArea: View {
    let accounts: [AccountState]

    var body: some View {
        HStack(spacing: DGSpace.s2) {
            if accounts.isEmpty {
                Text("No accounts").dgText(.body).foregroundStyle(Color.dg.textSecondary)
            } else {
                ForEach(accounts) { a in
                    VStack(alignment: .leading, spacing: 0) {
                        Text(a.config?.title ?? "Account \(a.id.rawValue)").dgText(.caption)
                            .foregroundStyle(Color.dg.textSecondary).lineLimit(1)
                        AccountStatusPill(state: a.registration, sipStatus: a.lastSIPStatus, reason: a.lastReason)
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, DGSpace.s4)
        .frame(minHeight: DGSize.topBar)
        .background(Color.dg.surface)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Accounts")
    }
}

struct MainContent: View {
    let store: AppStore

    var body: some View {
        let calls = store.state.callList
        Group {
            if let error = store.lastError {
                VStack(spacing: DGSpace.s4) {
                    ErrorBanner(error: error) { store.dismissError() }
                    callsOrEmpty(calls)
                }
            } else {
                callsOrEmpty(calls)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    @ViewBuilder private func callsOrEmpty(_ calls: [CallInfo]) -> some View {
        if calls.isEmpty {
            VStack(spacing: DGSpace.s2) {
                Image(systemName: "phone").symbolRenderingMode(.hierarchical).font(.system(size: 28))
                    .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
                Text(store.state.accounts.isEmpty ? "No accounts" : "No calls").dgText(.title)
                Text(store.state.accounts.isEmpty ? "Add an account to place and receive calls." : "Calls will appear here.")
                    .dgText(.body).foregroundStyle(Color.dg.textSecondary).multilineTextAlignment(.center)
            }
            .padding(DGSpace.s4)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollView {
                VStack(spacing: DGSpace.s2) {
                    ForEach(calls) { c in
                        HStack {
                            Text(c.remoteURI.isEmpty ? "Unknown" : c.remoteURI).dgText(.title).lineLimit(1)
                            Spacer(minLength: DGSpace.s2)
                            CallStateBadge(c.presentationInput)
                        }
                        .padding(DGSpace.s4)
                        .dgElevation(.e1)
                    }
                }
                .padding(DGSpace.s4)
            }
        }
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
            Button("Dismiss", action: dismiss).buttonStyle(.dg(.tertiary))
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
        return "\(a) account\(a == 1 ? "" : "s"), \(c) call\(c == 1 ? "" : "s")"
    }

    private var presentation: StatePresentation {
        switch store.engineStatus {
        case .starting: .init(color: DGColor.stateWarn, icon: .spinner, text: "Engine starting…", detail: nil)
        case .running: .init(color: DGColor.stateOk, icon: .symbol("checkmark.circle.fill"), text: "Engine ready", detail: nil)
        case .failed(let e): .init(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"),
                                   text: "Engine failed", detail: e.detail)
        case .stopped: .init(color: DGColor.stateEnded, icon: .symbol("phone.down.fill"), text: "Engine stopped", detail: nil)
        }
    }
}
