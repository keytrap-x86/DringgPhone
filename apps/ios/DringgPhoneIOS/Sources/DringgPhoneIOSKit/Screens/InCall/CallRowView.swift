import DringgAppCore
import DringgKit
import UIKit

/// One call of the multi-call list (shared `CallRowPresentation`): name, state badge, duration, the row actions in order
/// (hang up / decline last), the prominent one filled.
@MainActor
final class CallRowView: UIView {
    let durationLabel = UILabel.dg(.caption, color: DGLiquidPalette.stageInkSecondary, lines: 1)
    let callID: CallID
    private var glassButtons: [UIButton] = []
    private var buttonsWidthConstraint: NSLayoutConstraint?
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?

    init(row: CallRowPresentation, transfer: TransferPresentation?, supervised: SupervisedTransfer? = nil, perform: @escaping @MainActor (CallRowAction) -> Void) {
        callID = row.id
        super.init(frame: .zero)
        layer.cornerRadius = 18
        layer.cornerCurve = .continuous
        let avatar = MonogramAvatarView(size: 38, style: .tinted)
        avatar.configure(name: row.remoteName)
        let name = UILabel.dg(.title, color: DGLiquidPalette.stageInkPrimary)
        name.text = row.remoteName
        let badge = StateBadgeView()
        badge.apply(row.state)
        durationLabel.font = DGFont.tabular(.caption)
        durationLabel.textColor = DGLiquidPalette.stageInkSecondary
        durationLabel.isHidden = !row.showsDuration
        let top = UIStackView(arrangedSubviews: [badge, durationLabel])
        top.spacing = DGSpace.s2
        top.dgAdaptAxisForDynamicType(normalAlignment: .center, accessibilityAlignment: .leading)
        let infoText = UIStackView(arrangedSubviews: [name, top])
        infoText.axis = .vertical
        infoText.spacing = 2
        let infoHeader = UIStackView(arrangedSubviews: [avatar, infoText])
        infoHeader.axis = .horizontal
        infoHeader.alignment = .center
        infoHeader.spacing = DGSpace.s3
        let info = UIStackView(arrangedSubviews: [infoHeader])
        info.axis = .vertical
        info.spacing = DGSpace.s1
        if let t = transfer {
            let l = UILabel.dg(.caption, color: t.kind == .failed ? DGLiquidPalette.missedText : DGLiquidPalette.stageInkSecondary)
            l.text = t.text
            info.addArrangedSubview(l)
        }
        if row.onSpeaker {
            let l = UILabel.dg(.caption, color: DGLiquidPalette.callGreen)
            l.text = L("On speaker")
            info.addArrangedSubview(l)
        }
        let buttons = UIStackView()
        buttons.spacing = DGSpace.s2
        for a in row.actions {
            let (title, symbol, _) = Self.style(a)
            let isProminent = a == row.prominent || a == .answer || a == .decline || a == .hangUp
            var cfg: UIButton.Configuration = .filled()
            cfg.title = title
            cfg.image = UIImage(systemName: symbol)
            cfg.imagePadding = DGSpace.s1
            cfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(textStyle: .footnote)
            cfg.titleTextAttributesTransformer = UIConfigurationTextAttributesTransformer { a in
                var a = a; a.font = DGFont.font(.label); return a
            }
            cfg.cornerStyle = .capsule
            if isProminent {
                switch a {
                case .answer:
                    cfg.baseBackgroundColor = DGLiquidPalette.callGreen
                    cfg.baseForegroundColor = DGLiquidPalette.onCallGreen
                case .decline, .hangUp:
                    cfg.baseBackgroundColor = DGLiquidPalette.endRed
                    cfg.baseForegroundColor = DGLiquidPalette.onEndRed
                default:
                    cfg.baseBackgroundColor = .white
                    cfg.baseForegroundColor = DGLiquidPalette.stageGlassSelectedInk
                }
            } else {
                cfg.baseBackgroundColor = DGLiquidPalette.stageGlassFill
                cfg.baseForegroundColor = .white
            }
            let b = UIButton(configuration: cfg, primaryAction: UIAction { _ in perform(a) })
            b.titleLabel?.adjustsFontForContentSizeCategory = true
            let lockedSource = supervised?.sourceID == row.id && (a == .hold || a == .switchTo)
            b.isEnabled = !lockedSource && (a != .transfer || (row.transferEnabled && supervised == nil))
            b.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            b.accessibilityLabel = "\(title), \(row.remoteName)"
            if !isProminent { glassButtons.append(b) }
            buttons.addArrangedSubview(b)
        }
        let scroll = UIScrollView()
        scroll.showsHorizontalScrollIndicator = false
        scroll.addSubview(buttons)
        buttons.translatesAutoresizingMaskIntoConstraints = false
        let widthConstraint = buttons.widthAnchor.constraint(equalTo: scroll.frameLayoutGuide.widthAnchor)
        buttonsWidthConstraint = widthConstraint
        NSLayoutConstraint.activate([
            buttons.leadingAnchor.constraint(equalTo: scroll.contentLayoutGuide.leadingAnchor),
            buttons.trailingAnchor.constraint(equalTo: scroll.contentLayoutGuide.trailingAnchor),
            buttons.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor),
            buttons.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor),
            buttons.heightAnchor.constraint(equalTo: scroll.frameLayoutGuide.heightAnchor),
        ])
        buttons.dgAdaptAxisForDynamicType(normalAlignment: .fill, accessibilityAlignment: .fill) { [weak buttons, weak widthConstraint] isAccessibility in
            buttons?.distribution = isAccessibility ? .fill : .fillProportionally
            widthConstraint?.isActive = isAccessibility
        }
        let stack = UIStackView(arrangedSubviews: [info, scroll])
        stack.axis = .vertical
        stack.spacing = DGSpace.s2
        addSubview(stack)
        stack.pin(to: self, insets: NSDirectionalEdgeInsets(top: DGSpace.s3, leading: DGSpace.s3, bottom: DGSpace.s3, trailing: DGSpace.s3))
        info.isAccessibilityElement = true
        info.accessibilityLabel = [row.remoteName, row.state.text, row.onSpeaker ? L("on speaker") : nil, transfer?.text].compactMap { $0 }.joined(separator: ", ")

        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: CallRowView, _: UITraitCollection) in
            self.updateDarkStageChrome()
        }
        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateDarkStageChrome() }
        }
        updateDarkStageChrome()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    private func updateDarkStageChrome() {
        let hc = traitCollection.accessibilityContrast == .high
        let reduceTransparency = UIAccessibility.isReduceTransparencyEnabled
        backgroundColor = reduceTransparency
            ? (hc ? DGLiquidPalette.stageCardOpaqueHighContrast : DGLiquidPalette.stageCardOpaque)
            : (hc ? DGLiquidPalette.stageCardFillHighContrast : DGLiquidPalette.stageCardFill)
        layer.borderWidth = hc ? 1 : 0.5
        layer.borderColor = (hc ? DGLiquidPalette.stageCardRimHighContrast : DGLiquidPalette.stageCardRim).cgColor
        let glassFill = reduceTransparency
            ? (hc ? DGLiquidPalette.stageGlassOpaqueHighContrast : DGLiquidPalette.stageGlassOpaque)
            : (hc ? DGLiquidPalette.stageGlassFillHighContrast : DGLiquidPalette.stageGlassFill)
        let strokeColor = hc ? DGLiquidPalette.stageGlassRimHighContrast : DGLiquidPalette.stageGlassRim
        let strokeWidth: CGFloat = hc ? 1 : 0.5
        for b in glassButtons {
            var cfg = b.configuration ?? .filled()
            cfg.baseBackgroundColor = glassFill
            cfg.background.strokeColor = strokeColor
            cfg.background.strokeWidth = strokeWidth
            b.configuration = cfg
        }
    }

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
