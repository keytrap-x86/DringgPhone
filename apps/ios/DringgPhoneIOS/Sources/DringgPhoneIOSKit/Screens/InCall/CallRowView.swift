import DringgAppCore
import DringgKit
import UIKit

/// One call of the multi-call list (shared `CallRowPresentation`): name, state badge, duration, the row actions in order
/// (hang up / decline last), the prominent one filled.
@MainActor
final class CallRowView: UIView {
    let durationLabel = UILabel.dg(.caption, color: DGColor.textSecondary, lines: 1)
    let callID: CallID

    init(row: CallRowPresentation, transfer: TransferPresentation?, supervised: SupervisedTransfer? = nil, perform: @escaping @MainActor (CallRowAction) -> Void) {
        callID = row.id
        super.init(frame: .zero)
        backgroundColor = .dg(DGColor.surface)
        layer.cornerRadius = DGRadius.lg
        let name = UILabel.dg(.title)
        name.text = row.remoteName
        let badge = StateBadgeView()
        badge.apply(row.state)
        durationLabel.font = DGFont.tabular(.caption)
        durationLabel.isHidden = !row.showsDuration
        let top = UIStackView(arrangedSubviews: [badge, durationLabel])
        top.spacing = DGSpace.s2
        top.alignment = .center
        let info = UIStackView(arrangedSubviews: [name, top])
        info.axis = .vertical
        info.spacing = DGSpace.s1
        if let t = transfer {
            let l = UILabel.dg(.caption, color: t.kind == .failed ? DGColor.stateError : DGColor.textSecondary)
            l.text = t.text
            info.addArrangedSubview(l)
        }
        if row.onSpeaker {
            let l = UILabel.dg(.caption, color: DGColor.stateOk)
            l.text = L("On speaker")
            info.addArrangedSubview(l)
        }
        let buttons = UIStackView()
        buttons.spacing = DGSpace.s2
        buttons.distribution = .fillProportionally
        let compact = !traitCollection.preferredContentSizeCategory.isAccessibilityCategory
        buttons.axis = compact ? .horizontal : .vertical
        for a in row.actions {
            let (title, symbol, color) = Self.style(a)
            var cfg: UIButton.Configuration = (a == row.prominent || a == .answer || a == .decline || a == .hangUp) ? .filled() : .gray()
            cfg.title = title
            cfg.image = UIImage(systemName: symbol)
            cfg.imagePadding = DGSpace.s1
            cfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(textStyle: .footnote)
            cfg.titleTextAttributesTransformer = UIConfigurationTextAttributesTransformer { a in
                var a = a; a.font = DGFont.font(.label); return a
            }
            cfg.cornerStyle = .capsule
            if a == .answer || a == .decline || a == .hangUp || a == row.prominent {
                cfg.baseBackgroundColor = .dg(color)
                cfg.baseForegroundColor = .dg(a == .decline || a == .hangUp ? DGColor.onDestructive : DGColor.onAccent)
            }
            let b = UIButton(configuration: cfg, primaryAction: UIAction { _ in perform(a) })
            let lockedSource = supervised?.sourceID == row.id && (a == .hold || a == .switchTo)
            b.isEnabled = !lockedSource && (a != .transfer || (row.transferEnabled && supervised == nil))
            b.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            b.accessibilityLabel = "\(title), \(row.remoteName)"
            buttons.addArrangedSubview(b)
        }
        let scroll = UIScrollView()
        scroll.showsHorizontalScrollIndicator = false
        scroll.addSubview(buttons)
        buttons.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            buttons.leadingAnchor.constraint(equalTo: scroll.contentLayoutGuide.leadingAnchor),
            buttons.trailingAnchor.constraint(equalTo: scroll.contentLayoutGuide.trailingAnchor),
            buttons.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor),
            buttons.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor),
            buttons.heightAnchor.constraint(equalTo: scroll.frameLayoutGuide.heightAnchor),
        ])
        if !compact { buttons.widthAnchor.constraint(equalTo: scroll.frameLayoutGuide.widthAnchor).isActive = true }
        let stack = UIStackView(arrangedSubviews: [info, scroll])
        stack.axis = .vertical
        stack.spacing = DGSpace.s2
        addSubview(stack)
        stack.pin(to: self, insets: NSDirectionalEdgeInsets(top: DGSpace.s3, leading: DGSpace.s3, bottom: DGSpace.s3, trailing: DGSpace.s3))
        info.isAccessibilityElement = true
        info.accessibilityLabel = [row.remoteName, row.state.text, row.onSpeaker ? L("on speaker") : nil, transfer?.text].compactMap { $0 }.joined(separator: ", ")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    static func style(_ a: CallRowAction) -> (String, String, ColorToken) {
        switch a {
        case .answer: (L("Answer"), "phone.fill", DGColor.stateOk)
        case .decline: (L("Decline"), "phone.down.fill", DGColor.destructive)
        case .switchTo: (L("Switch"), "arrow.left.arrow.right", DGColor.accent)
        case .hold: (L("Hold"), "pause.fill", DGColor.accent)
        case .transfer: (L("Transfer"), "arrow.turn.up.right", DGColor.accent)
        case .hangUp: (L("End"), "phone.down.fill", DGColor.destructive)
        case .dismiss: (L("Dismiss"), "xmark", DGColor.accent)
        }
    }
}
