import DringgAppCore
import SwiftUI

/// Settings > Audio: microphone and speaker pickers and the microphone-access notice. Choices apply immediately,
/// also during a call (logic unchanged in `AudioDeviceModel`). No level meters: the core does not provide levels yet.
struct AudioPane: View {
    @Bindable var model: AudioDeviceModel

    var body: some View {
        Form {
            Section(L("Devices")) {
                picker(L("Microphone"), choices: model.inputChoices, selected: model.preference.input) { k in Task { await model.selectInput(k) } }
                picker(L("Speaker"), choices: model.outputChoices, selected: model.preference.output) { k in Task { await model.selectOutput(k) } }
                ForEach(model.notices, id: \.self) { n in
                    Label(n, systemImage: "exclamationmark.triangle.fill").dgText(.caption).foregroundStyle(Color.dg.stateWarn)
                }
                if let e = model.error {
                    HStack(alignment: .top) {
                        Label("\(e.title). \(e.detail)", systemImage: "exclamationmark.triangle.fill").dgText(.caption)
                            .foregroundStyle(Color.dg.stateError)
                        Spacer(minLength: 0)
                        Button(L("Dismiss")) { model.dismissError() }
                    }
                }
            }
            if model.showsMicrophoneNotice {
                Section(L("Microphone access")) { MicrophoneAccessNotice(model: model) }
            }
        }
        .formStyle(.grouped)
        .scrollDisabled(true)
        .frame(width: 480)
        .fixedSize(horizontal: false, vertical: true)
    }

    private func picker(_ title: String, choices: [AudioChoice], selected: AudioDeviceKey?,
                        select: @escaping @MainActor @Sendable (AudioDeviceKey?) -> Void) -> some View {
        Picker(title, selection: Binding(get: { selected }, set: select)) {
            ForEach(choices) { c in
                Text(c.connected ? AttributedString(c.title) : struck(c.title)).tag(c.key)
            }
        }
        .accessibilityLabel(title)
        .help(L("Applies immediately, also during a call. \u{201C}System default\u{201D} follows the Mac's current device."))
    }

    private func struck(_ s: String) -> AttributedString {
        var a = AttributedString(s)
        a.strikethroughStyle = .single
        return a
    }
}
