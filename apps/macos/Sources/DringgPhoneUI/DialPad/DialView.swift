import DringgAppCore
import DringgKit
import SwiftUI

/// 3x4 key grid (spec 7). `onKey` receives the digit; `onLongPressZero` is optional (dial field only).
struct PadGrid: View {
    let onKey: (Character) -> Void
    var onLongPressZero: (() -> Void)?
    var keyHeight: CGFloat = 44

    var body: some View {
        let cols = Array(repeating: GridItem(.flexible(), spacing: DGSpace.s2), count: 3)
        LazyVGrid(columns: cols, spacing: DGSpace.s2) {
            ForEach(Array(DialInput.keys.enumerated()), id: \.offset) { _, k in
                let key = PadKey(digit: k.digit, letters: k.letters, height: keyHeight, onKey: onKey,
                                 onLongPress: k.digit == "0" ? onLongPressZero : nil)
                key
            }
        }
    }
}

private struct PadKey: View {
    let digit: Character
    let letters: String
    let height: CGFloat
    let onKey: (Character) -> Void
    let onLongPress: (() -> Void)?

    var body: some View {
        let button = Button { onKey(digit) } label: {
            VStack(spacing: 0) {
                Text(String(digit)).dgText(.title)
                Text(letters).dgText(.caption).foregroundStyle(Color.dg.textSecondary).frame(height: 12)
            }
            .frame(maxWidth: .infinity, minHeight: height)
        }
        .buttonStyle(.dg(.secondary))
        .accessibilityLabel(DialInput.accessibilityLabel(digit: digit, letters: letters == "+" ? "" : letters))
        .help(onLongPress != nil ? L("Hold to enter +") : "")
        if let onLongPress {
            button.simultaneousGesture(LongPressGesture(minimumDuration: 0.5).onEnded { _ in onLongPress() })
                .accessibilityAction(named: L("Plus")) { onLongPress() }
        } else {
            button
        }
    }
}

struct DialView: View {
    let store: AppStore
    @Bindable var model: DialPadModel
    let navigation: AppNavigation
    @FocusState private var fieldFocused: Bool

    var body: some View {
        if store.state.profiles.isEmpty {
            noAccounts
        } else {
            dialer
        }
    }

    /// Nothing can be dialled without an account: the primary action is to add one (in Settings).
    private var noAccounts: some View {
        VStack(spacing: DGSpace.s3) {
            Image(systemName: "person.crop.circle.badge.plus").font(.system(size: 32))
                .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
            Text(L("No accounts")).dgText(.title)
            Text(L("Add a SIP account to place and receive calls.")).dgText(.body)
                .foregroundStyle(Color.dg.textSecondary).multilineTextAlignment(.center)
            Button(L("Add account\u{2026}")) { navigation.requestAddAccount() }
                .buttonStyle(.dg(.primary)).accessibilityLabel(L("Add account"))
        }
        .padding(DGSpace.s4)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var dialer: some View {
        ScrollView {
            VStack(spacing: DGSpace.s3) {
                if model.showsAccountSelector {
                    HStack {
                        Text(L("Call from")).dgText(.label).foregroundStyle(Color.dg.textSecondary)
                        Picker(L("Call from"), selection: Binding(get: { model.effectiveProfile?.id }, set: { model.selectedProfile = $0 })) {
                            ForEach(model.dialable) { Text($0.settings.title).tag(Optional($0.id)) }
                        }
                        .labelsHidden().accessibilityLabel(L("Call from account"))
                    }
                } else if let p = model.effectiveProfile {
                    Text(L("Calling from \(p.settings.title)")).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                }

                HStack(spacing: DGSpace.s2) {
                    TextField(L("Number or SIP address"), text: $model.text)
                        .textFieldStyle(.plain).dgText(.heading)
                        .focused($fieldFocused)
                        .disableAutocorrection(true)
                        .onSubmit { Task { await model.call() } }
                        .onChange(of: model.text) { old, new in model.textChanged(old: old, new: new) }
                        .accessibilityLabel(L("Number or SIP address"))
                    if !model.text.isEmpty {
                        Button { model.backspace() } label: { Image(systemName: "delete.left") }
                            .buttonStyle(.dg(.tertiary)).accessibilityLabel(L("Delete last character"))
                    }
                }
                .padding(.horizontal, DGSpace.s3)
                .frame(minHeight: DGSize.textInputHeight + 8)
                .dgElevation(.e1)

                if model.dtmfTarget != nil {
                    Picker(L("Pad keys"), selection: $model.padMode) {
                        Text(L("Send tones")).tag(DialPadModel.PadMode.tones)
                        Text(L("Dial a new call")).tag(DialPadModel.PadMode.dial)
                    }
                    .pickerStyle(.segmented).labelsHidden().accessibilityLabel(L("What the pad keys do"))
                    if model.padSendsTones {
                        Label(model.sentTones.isEmpty ? L("Keys are sent as tones to the call on the speaker")
                                                      : L("Keys are sent as tones to the call on the speaker: \(model.sentTones)"),
                              systemImage: "dot.radiowaves.right").dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }

                PadGrid(onKey: { k in Task { await model.press(k) } }, onLongPressZero: { model.longPressZero() })

                if let e = model.error {
                    HStack(alignment: .top, spacing: DGSpace.s2) {
                        Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.dg.stateError)
                        Text(e.detail).dgText(.body).foregroundStyle(Color.dg.stateError)
                        Spacer(minLength: 0)
                    }
                    .accessibilityElement(children: .combine)
                }

                let reason = model.disabledReason
                Button { Task { await model.call() } } label: {
                    Label(L("Call"), systemImage: "phone.fill").frame(maxWidth: .infinity)
                }
                .buttonStyle(.dg(.primary))
                .disabled(reason != nil)
                .accessibilityLabel(L("Call"))
                .accessibilityHint(reason ?? L("Places a call to the entered number"))
                if let reason {
                    Text(reason).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                }
            }
            .padding(DGSpace.s4)
            .frame(maxWidth: 420)
            .frame(maxWidth: .infinity)
        }
        .onChange(of: navigation.dialFocusRequest) { _, _ in fieldFocused = true }
        .onAppear { model.onCallPlaced = { navigation.tab = .calls } }
    }
}
