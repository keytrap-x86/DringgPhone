import DringgAppCore
import SwiftUI

struct HostedDevicesSheet: View {
    let store: AppStore
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: DGSpace.s3) {
            Text(L("Hosted devices")).dgText(.heading)
            Text(L("Devices using the same SIP account connect automatically. An online computer receives incoming calls before a phone.")).dgText(.body)
                .foregroundStyle(Color.dg.textSecondary)
            if store.state.profiles.isEmpty {
                Text(L("Add a SIP account to see its current master device.")).dgText(.caption)
                    .foregroundStyle(Color.dg.textSecondary)
            }
            ForEach(store.state.profiles) { profile in
                VStack(alignment: .leading, spacing: DGSpace.s1) {
                    Text(profile.settings.title).dgText(.title)
                    Text(store.hostedGateway.masterText(for: profile.id) ?? L("Current master: unknown (reconnecting)"))
                        .dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                }
            }
            if let problem = store.hostedGateway.problem {
                Text(problem.message).dgText(.caption).foregroundStyle(Color.dg.stateWarn)
            }
            HStack { Spacer(); Button(L("Done")) { dismiss() }.keyboardShortcut(.cancelAction) }
        }
        .padding(DGSpace.s4).frame(width: 420)
        .background(Color.dg.bg).foregroundStyle(Color.dg.text)
    }
}
