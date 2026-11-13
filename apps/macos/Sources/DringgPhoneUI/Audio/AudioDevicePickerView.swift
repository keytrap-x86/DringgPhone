import AppKit
import SwiftUI

/// Compact microphone and speaker pickers (spec "Audio device picker"; the core has no separate ringer device, so there
/// are two). Lives in the Accounts tab's App section, the only settings area until MAC-011. No level meters: the core
/// does not provide levels yet.
struct AudioDevicePicker: View {
    @Bindable var model: AudioDeviceModel

    var body: some View {
        VStack(alignment: .leading, spacing: DGSpace.s2) {
            Text("Audio devices").dgText(.label).foregroundStyle(Color.dg.textSecondary)
            row("Microphone", choices: model.inputChoices, selected: model.preference.input) { k in Task { await model.selectInput(k) } }
            row("Speaker", choices: model.outputChoices, selected: model.preference.output) { k in Task { await model.selectOutput(k) } }
            ForEach(model.notices, id: \.self) { n in
                Label(n, systemImage: "exclamationmark.triangle.fill").dgText(.caption).foregroundStyle(Color.dg.stateWarn)
            }
            if let e = model.error {
                HStack(alignment: .top) {
                    Label("\(e.title). \(e.detail)", systemImage: "exclamationmark.triangle.fill").dgText(.caption)
                        .foregroundStyle(Color.dg.stateError)
                    Spacer(minLength: 0)
                    Button("Dismiss") { model.dismissError() }.buttonStyle(.dg(.tertiary))
                }
            }
            MicrophoneAccessNotice(model: model)
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Audio devices")
    }

    private func row(_ title: String, choices: [AudioChoice], selected: AudioDeviceKey?,
                     select: @escaping @MainActor @Sendable (AudioDeviceKey?) -> Void) -> some View {
        HStack {
            Text(title).dgText(.body).frame(width: 90, alignment: .leading)
            Picker(title, selection: Binding(get: { selected }, set: select)) {
                ForEach(choices) { c in
                    Text(c.connected ? AttributedString(c.title) : struck(c.title)).tag(c.key)
                }
            }
            .labelsHidden().accessibilityLabel(title)
            .help("Applies immediately, also during a call. \u{201C}System default\u{201D} follows the Mac's current device.")
        }
    }

    private func struck(_ s: String) -> AttributedString {
        var a = AttributedString(s)
        a.strikethroughStyle = .single
        return a
    }
}

/// Shown when macOS has the microphone switched off for the app. Status only; macOS does the prompting.
struct MicrophoneAccessNotice: View {
    let model: AudioDeviceModel

    var body: some View {
        if model.showsMicrophoneNotice {
            HStack(alignment: .top, spacing: DGSpace.s2) {
                Image(systemName: "mic.slash.fill").foregroundStyle(Color.dg.stateWarn).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(model.microphone.headline).dgText(.label)
                    if let d = model.microphone.detail { Text(d).dgText(.caption).foregroundStyle(Color.dg.textSecondary) }
                }
                Spacer(minLength: DGSpace.s2)
                Button("Open System Settings") { NSWorkspace.shared.open(MicrophoneAccess.settingsURL) }
                    .buttonStyle(.dg(.secondary)).accessibilityLabel("Open microphone privacy settings in System Settings")
            }
            .padding(DGSpace.s3)
            .background(RoundedRectangle(cornerRadius: DGRadius.md).fill(Color.dg.surfaceSunken))
            .accessibilityElement(children: .contain)
        }
    }
}
