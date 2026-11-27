import DringgAppCore
import UIKit

/// A compact incoming-call destination beside the account picker, with optional native actions.
@MainActor
final class MasterDeviceNoticeView: UIView {
    var onReceiveHere: (@MainActor () -> Void)?
    var onAutomatic: (@MainActor () -> Void)?
    private let icon = UIImageView()
    private let headline = UILabel.dg(.caption, color: DGColor.textSecondary, lines: 1)
    private let account = UILabel.dg(.caption, color: DGColor.textTertiary, lines: 1)
    private let receive = UIButton(type: .system)
    private let options = UIButton(type: .system)
    private let progress = UIActivityIndicatorView(style: .medium)
    private let feedback = UILabel.dg(.caption, color: DGColor.stateError, lines: 1)

    init() {
        super.init(frame: .zero)
        accessibilityIdentifier = "master-device-notice"
        insetsLayoutMarginsFromSafeArea = false
        icon.contentMode = .scaleAspectFit; icon.isAccessibilityElement = false
        icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: 12)
        icon.widthAnchor.constraint(equalToConstant: 14).isActive = true
        icon.heightAnchor.constraint(equalToConstant: 14).isActive = true
        progress.widthAnchor.constraint(equalToConstant: 14).isActive = true
        progress.heightAnchor.constraint(equalToConstant: 14).isActive = true
        progress.hidesWhenStopped = true
        for label in [headline, account, feedback] {
            label.lineBreakMode = .byTruncatingTail
            label.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        }
        let labels = UIStackView(arrangedSubviews: [headline, account, feedback])
        labels.axis = .vertical; labels.spacing = 2
        labels.setContentHuggingPriority(.defaultLow, for: .horizontal)
        var primary = UIButton.Configuration.plain()
        primary.title = L("Receive here")
        primary.baseForegroundColor = .dg(DGColor.accent)
        primary.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: DGSpace.s1, bottom: 0, trailing: DGSpace.s1)
        primary.titleTextAttributesTransformer = UIConfigurationTextAttributesTransformer { attributes in
            var attributes = attributes; attributes.font = DGFont.font(.caption); return attributes
        }
        receive.configuration = primary
        receive.accessibilityIdentifier = "receive-calls-here"
        receive.accessibilityLabel = L("Receive calls here")
        receive.setContentCompressionResistancePriority(.required, for: .horizontal)
        receive.addAction(UIAction { [weak self] _ in self?.onReceiveHere?() }, for: .touchUpInside)
        receive.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        var menu = UIButton.Configuration.plain()
        menu.image = UIImage(systemName: "ellipsis")
        menu.baseForegroundColor = .dg(DGColor.textSecondary)
        options.configuration = menu
        options.accessibilityIdentifier = "master-device-options"
        options.accessibilityLabel = L("Call routing options")
        options.showsMenuAsPrimaryAction = true
        options.widthAnchor.constraint(equalToConstant: DGMobile.touchTarget).isActive = true
        options.heightAnchor.constraint(equalToConstant: DGMobile.touchTarget).isActive = true
        options.menu = UIMenu(children: [UIAction(title: L("Use automatic selection"), identifier: UIAction.Identifier("automatic-master")) { [weak self] _ in self?.onAutomatic?() }])
        let content = UIStackView(arrangedSubviews: [icon, progress, labels, receive, options])
        content.alignment = .center; content.spacing = DGSpace.s2
        addSubview(content); content.pin(to: self)
        heightAnchor.constraint(greaterThanOrEqualToConstant: 40).isActive = true
        shouldGroupAccessibilityChildren = true
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    func apply(accountTitle: String?, notice: HostedMasterNotice) {
        let unknown = notice.destination == .unknown
        switch notice.destination {
        case .unknown: headline.text = L("Reconnecting…")
        case .unavailable: headline.text = L("No device available")
        case .thisDevice: headline.text = L("Calls on this iPhone")
        case .otherDevice(let name, _): headline.text = L("Calls on \(name)")
        }
        headline.accessibilityLabel = headline.text
        headline.accessibilityHint = notice.pending ? L("Updating master device…") : notice.unavailableReason
        account.text = accountTitle; account.isHidden = accountTitle == nil
        icon.image = UIImage(systemName: notice.symbol)
        icon.tintColor = .dg(notice.isThisDevice ? DGColor.stateOk : DGColor.textSecondary)
        icon.isHidden = notice.pending
        if notice.pending { progress.startAnimating() } else { progress.stopAnimating() }
        receive.isHidden = unknown || notice.pending || !notice.canReceiveHere || notice.isThisDevice
        options.isHidden = unknown || notice.pending || !notice.canUseAutomatic
        feedback.text = notice.failure; feedback.isHidden = unknown || notice.failure == nil
    }
}
