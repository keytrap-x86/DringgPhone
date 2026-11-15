import AppKit
import DringgAppCore
import SwiftUI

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
                Button(L("Open System Settings")) { NSWorkspace.shared.open(MicrophoneAccess.settingsURL) }
                    .buttonStyle(.dg(.secondary)).accessibilityLabel(L("Open microphone privacy settings in System Settings"))
            }
            .padding(DGSpace.s3)
            .background(RoundedRectangle(cornerRadius: DGRadius.md).fill(Color.dg.surfaceSunken))
            .accessibilityElement(children: .contain)
        }
    }
}
