import DringgAppCore
import UIKit

/// Automatic account presence is independent of the existing private APNs gateway setup.
@MainActor
final class HostedDevicesViewController: UIViewController {
    private let env: AppEnvironment
    private let state = UIStackView()
    private var observation: ObservationLoop?

    init(env: AppEnvironment) {
        self.env = env
        super.init(nibName: nil, bundle: nil)
        title = L("Hosted devices")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = DGLiquidPalette.canvas
        navigationItem.largeTitleDisplayMode = .never
        state.axis = .vertical
        state.spacing = DGSpace.s3
        let explanation = UILabel.dg(.body, color: DGLiquidPalette.inkPrimary)
        explanation.text = L("Devices using the same SIP account connect automatically. An online computer receives incoming calls before a phone.")
        let scrollStack = DGVerticalScrollStack(spacing: DGSpace.s3)
        scrollStack.stack.addArrangedSubview(explanation)
        scrollStack.stack.addArrangedSubview(state)
        scrollStack.attach(to: view, topInset: DGSpace.s4, bottomInset: DGSpace.s4)
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    private func render() {
        let model = env.store.hostedGateway
        state.arrangedSubviews.forEach { $0.removeFromSuperview() }
        if env.store.state.profiles.isEmpty {
            let label = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
            label.text = L("Add a SIP account to see its current master device.")
            state.addArrangedSubview(label)
        }
        for profile in env.store.state.profiles {
            let card = HostedDeviceCardView(
                title: profile.settings.title,
                subtitle: model.masterText(for: profile.id) ?? L("Current master: unknown (reconnecting)")
            )
            state.addArrangedSubview(card)
        }
        if let problem = model.problem {
            let label = UILabel.dg(.caption, color: DGLiquidPalette.warnAmber)
            label.text = problem.message
            state.addArrangedSubview(label)
        }
    }
}

@MainActor
private final class HostedDeviceCardView: UIView {
    init(title: String, subtitle: String) {
        super.init(frame: .zero)
        backgroundColor = DGLiquidPalette.card
        layer.cornerRadius = 16
        layer.cornerCurve = .continuous
        let avatar = MonogramAvatarView(size: 36, style: .tinted)
        avatar.configure(name: title)
        let titleLabel = UILabel.dg(.body, color: DGLiquidPalette.inkPrimary)
        titleLabel.font = UIFontMetrics(forTextStyle: .body).scaledFont(for: UIFont.systemFont(ofSize: 16, weight: .semibold))
        titleLabel.text = title
        let subLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
        subLabel.text = subtitle
        let texts = UIStackView(arrangedSubviews: [titleLabel, subLabel])
        texts.axis = .vertical
        texts.spacing = 2
        let row = UIStackView(arrangedSubviews: [avatar, texts])
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = DGSpace.s3
        addSubview(row)
        row.pin(to: self, insets: NSDirectionalEdgeInsets(top: 12, leading: 14, bottom: 12, trailing: 14))
        updateBorder()
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: HostedDeviceCardView, _: UITraitCollection) in
            self.updateBorder()
        }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    private func updateBorder() {
        let hc = traitCollection.accessibilityContrast == .high
        layer.borderWidth = hc ? 1 : 0.5
        layer.borderColor = (hc ? DGLiquidPalette.highContrastBorder : DGLiquidPalette.hairline)
            .resolvedColor(with: traitCollection).cgColor
    }
}
