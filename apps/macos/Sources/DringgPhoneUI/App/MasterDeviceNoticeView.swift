import DringgAppCore
import SwiftUI

/// A single receiving-calls row, shared by every main-window tab beneath the account header.
struct MasterDeviceNoticeView: View {
    let accountTitle: String?
    let notice: HostedMasterNotice
    let receiveHere: () -> Void
    let useAutomatic: () -> Void

    private var unknown: Bool { notice.destination == .unknown }
    private var status: String {
        switch notice.destination {
        case .unknown: L("Reconnecting…")
        case .unavailable: L("No device available")
        case .thisDevice: L("Calls on this Mac")
        case .otherDevice(let name, _): L("Calls on \(name)")
        }
    }

    var body: some View {
        HStack(spacing: DGSpace.s2) {
            if notice.pending {
                ProgressView().controlSize(.mini).frame(width: 12, height: 12)
                    .accessibilityLabel(L("Updating master device…"))
            } else {
                Image(systemName: notice.symbol).font(.system(size: 12))
                    .foregroundStyle(notice.isThisDevice ? Color.dg.stateOk : Color.dg.textSecondary)
                    .frame(width: 12).accessibilityHidden(true)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(status).dgText(.body).foregroundStyle(Color.dg.textSecondary)
                    .lineLimit(1).truncationMode(.tail)
                    .accessibilityLabel(status).help(status)
                if let accountTitle {
                    Text(accountTitle).dgText(.caption).foregroundStyle(Color.dg.textTertiary)
                        .lineLimit(1).truncationMode(.tail).help(accountTitle)
                }
                if let failure = notice.failure, !unknown {
                    Text(failure).dgText(.caption).foregroundStyle(Color.dg.stateError)
                        .lineLimit(1).help(failure).accessibilityLabel(failure)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if !unknown && !notice.pending {
                if notice.canReceiveHere && !notice.isThisDevice {
                    Button(L("Receive here"), action: receiveHere)
                        .buttonStyle(.dg(.tertiary)).fixedSize()
                        .accessibilityIdentifier("receive-calls-here")
                        .accessibilityLabel(L("Receive calls here")).help(L("Receive calls here"))
                }
                if notice.canUseAutomatic {
                    Menu {
                        Button(L("Use automatic selection"), action: useAutomatic)
                            .accessibilityIdentifier("automatic-master")
                    } label: {
                        Image(systemName: "ellipsis").foregroundStyle(Color.dg.textSecondary)
                            .frame(width: DGSize.controlHeight, height: DGSize.controlHeight)
                    }
                    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                    .accessibilityLabel(L("Call routing options"))
                    .accessibilityIdentifier("master-device-options")
                    .help(L("Call routing options"))
                }
            }
        }
        .padding(.vertical, DGSpace.s1)
        .frame(maxWidth: .infinity, minHeight: unknown ? 40 : 44, alignment: .leading)
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("master-device-notice")
    }
}
