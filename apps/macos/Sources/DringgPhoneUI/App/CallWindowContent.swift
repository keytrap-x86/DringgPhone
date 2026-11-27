import AppKit
import DringgAppCore
import SwiftUI

struct CallWindowContent: View {
    let store: AppStore
    let audio: AudioDeviceModel
    let contacts: ContactsModel
    let newCall: () -> Void
    let hideWhenEmpty: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text(L("Calls")).dgText(.heading)
                Spacer()
                Button(action: newCall) { Label(L("New call"), systemImage: "phone.badge.plus") }
                    .buttonStyle(.dg(.secondary))
            }
            .padding(DGSpace.s4)
            Divider().overlay(Color.dg.borderSubtle)
            if let error = store.lastError { ErrorBanner(error: error) { store.dismissError() } }
            CallsView(store: store, audio: audio, contacts: contacts)
        }
        .frame(minWidth: 320, minHeight: 440)
        .background(Color.dg.bg)
        .foregroundStyle(Color.dg.text)
        .focusable().focusEffectDisabled()
        .onKeyPress(characters: CharacterSet(charactersIn: "0123456789*#")) { press in
            guard CallToneKeyInput.permitsTones(press.modifiers), let call = store.dtmfTarget,
                  !(NSApp.keyWindow?.firstResponder is NSTextView),
                  NSApp.keyWindow?.sheetParent == nil,
                  NSApp.keyWindow?.attachedSheet == nil else { return .ignored }
            Task { await store.sendDTMF(press.characters, for: call) }
            return .handled
        }
        .task {
            if !contacts.loaded { try? await contacts.load() }
            acknowledgeMissedCalls()
        }
        .onChange(of: store.state.missedCalls.count) { _, _ in acknowledgeMissedCalls() }
        .onChange(of: store.state.calls.keys.sorted { $0.rawValue < $1.rawValue }) { old, new in
            if !old.isEmpty && new.isEmpty { hideWhenEmpty() }
        }
        .onReceive(NotificationCenter.default.publisher(for: NSWindow.didBecomeKeyNotification)) { _ in acknowledgeMissedCalls() }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            acknowledgeMissedCalls()
            audio.refreshMicrophone()
        }
    }

    private func acknowledgeMissedCalls() {
        guard NSApp.isActive, let window = NSApp.keyWindow,
              window.identifier?.rawValue == "dringg-call-window", window.isVisible else { return }
        store.clearMissedCalls()
    }
}

enum CallToneKeyInput {
    static func permitsTones(_ modifiers: EventModifiers) -> Bool {
        modifiers.intersection([.command, .control, .option]).isEmpty
    }
}

struct CallAudioControls: View {
    let audio: AudioDeviceModel
    @State private var expanded = false

    var body: some View {
        DisclosureGroup(L("Audio devices"), isExpanded: $expanded) {
            VStack(alignment: .leading, spacing: DGSpace.s2) {
                Picker(L("Microphone"), selection: Binding(get: { audio.preference.input }, set: { key in
                    Task { await audio.selectInput(key) }
                })) {
                    ForEach(audio.inputChoices) { choice in Text(choice.title).tag(choice.key) }
                }
                Picker(L("Speaker"), selection: Binding(get: { audio.preference.output }, set: { key in
                    Task { await audio.selectOutput(key) }
                })) {
                    ForEach(audio.outputChoices) { choice in Text(choice.title).tag(choice.key) }
                }
                ForEach(audio.notices, id: \.self) { Text($0).dgText(.caption).foregroundStyle(Color.dg.stateWarn) }
                if let error = audio.error {
                    Text(error.detail).dgText(.caption).foregroundStyle(Color.dg.stateError)
                    Button(L("Dismiss")) { audio.dismissError() }.buttonStyle(.dg(.tertiary))
                }
            }
            .padding(.top, DGSpace.s2)
        }
        .dgText(.body)
        .padding(DGSpace.s3)
        .dgElevation(.e1)
    }
}
