import DringgAppCore
import UIKit

/// Automatic account presence is independent of the existing private APNs gateway setup.
@MainActor
final class HostedDevicesViewController: UIViewController {
    private let env: AppEnvironment
    private let content = UIStackView()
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
        view.backgroundColor = .dg(DGColor.bg)
        let scroll = UIScrollView()
        content.axis = .vertical; content.spacing = DGSpace.s3
        state.axis = .vertical; state.spacing = DGSpace.s3
        view.addSubview(scroll); scroll.addSubview(content)
        scroll.translatesAutoresizingMaskIntoConstraints = false; content.translatesAutoresizingMaskIntoConstraints = false
        let safe = view.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            scroll.leadingAnchor.constraint(equalTo: safe.leadingAnchor), scroll.trailingAnchor.constraint(equalTo: safe.trailingAnchor),
            scroll.topAnchor.constraint(equalTo: safe.topAnchor), scroll.bottomAnchor.constraint(equalTo: safe.bottomAnchor),
            content.leadingAnchor.constraint(equalTo: scroll.contentLayoutGuide.leadingAnchor, constant: DGSpace.s4),
            content.trailingAnchor.constraint(equalTo: scroll.contentLayoutGuide.trailingAnchor, constant: -DGSpace.s4),
            content.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor, constant: DGSpace.s4),
            content.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor, constant: -DGSpace.s4),
            content.widthAnchor.constraint(equalTo: scroll.frameLayoutGuide.widthAnchor, constant: -2 * DGSpace.s4),
        ])
        let explanation = UILabel.dg(.body)
        explanation.text = L("Devices using the same SIP account connect automatically. An online computer receives incoming calls before a phone.")
        content.addArrangedSubview(explanation)
        content.addArrangedSubview(state)
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    private func render() {
        let model = env.store.hostedGateway
        state.arrangedSubviews.forEach { $0.removeFromSuperview() }
        if env.store.state.profiles.isEmpty {
            let label = UILabel.dg(.caption, color: DGColor.textSecondary)
            label.text = L("Add a SIP account to see its current master device.")
            state.addArrangedSubview(label)
        }
        for profile in env.store.state.profiles {
            let label = UILabel.dg(.body)
            label.text = "\(profile.settings.title)\n\(model.masterText(for: profile.id) ?? L("Current master: unknown (reconnecting)"))"
            state.addArrangedSubview(label)
        }
        if let problem = model.problem {
            let label = UILabel.dg(.caption, color: DGColor.stateWarn)
            label.text = problem.message
            state.addArrangedSubview(label)
        }
    }
}
