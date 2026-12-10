import DringgAppCore
import DringgKit
import UIKit

/// Blind-transfer sheet (shared `TransferSheetModel`): destination with the dial field's input rules, the core's error inline,
/// Transfer disabled with its reason. Progress then shows on the call screen (`TransferPresentation`).
@MainActor
final class TransferViewController: UIViewController {
    private let model: TransferSheetModel
    private let field = FormTextField(placeholder: L("Number or SIP address"))
    private let errorLabel = UILabel.dg(.caption, color: DGColor.stateError)
    private let reasonLabel = UILabel.dg(.caption, color: DGColor.textSecondary)
    private var transferButton: UIButton!
    private var observation: ObservationLoop?

    init(model: TransferSheetModel) {
        self.model = model
        super.init(nibName: nil, bundle: nil)
        title = L("Transfer")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .dg(DGColor.surfaceRaised)
        navigationItem.leftBarButtonItem = UIBarButtonItem(systemItem: .cancel, primaryAction: UIAction { [weak self] _ in self?.dismiss(animated: true) })
        let heading = UILabel.dg(.title)
        heading.text = L("Transfer \(model.remoteName)")
        let explain = UILabel.dg(.caption, color: DGColor.textSecondary)
        explain.text = L("Blind transfer: \(model.remoteName) is asked to call this number, and you leave the call. Hold the call first if they should not hear the hand-over.")
        field.keyboardType = .emailAddress   // numbers and SIP addresses
        field.returnKeyType = .go
        field.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            let old = model.destination
            model.destination = field.text ?? ""
            model.destinationChanged(old: old, new: model.destination)
        }, for: .editingChanged)
        field.addAction(UIAction { [weak self] _ in self?.submit() }, for: .editingDidEndOnExit)
        let destinationField = FormField(title: L("Transfer to"), control: field)
        var cfg = UIButton.Configuration.filled()
        cfg.title = L("Transfer")
        cfg.image = UIImage(systemName: "arrow.turn.up.right")
        cfg.imagePadding = DGSpace.s2
        cfg.cornerStyle = .large
        transferButton = UIButton(configuration: cfg, primaryAction: UIAction { [weak self] _ in self?.submit() })
        transferButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        let stack = UIStackView(arrangedSubviews: [heading, explain, destinationField, errorLabel, transferButton, reasonLabel])
        stack.axis = .vertical
        stack.spacing = DGSpace.s3
        let scroll = UIScrollView()
        view.addSubview(scroll)
        scroll.pin(to: view)
        scroll.addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            stack.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor, constant: DGSpace.s4),
            stack.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor, constant: -DGSpace.s4),
            stack.leadingAnchor.constraint(equalTo: view.readableContentGuide.leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: view.readableContentGuide.trailingAnchor),
        ])
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        field.becomeFirstResponder()
    }

    private func render() {
        if field.text != model.destination { field.text = model.destination }
        errorLabel.text = model.error.map { "\($0.title): \($0.detail)" }
        errorLabel.isHidden = model.error == nil
        let reason = model.disabledReason
        transferButton.isEnabled = reason == nil
        transferButton.accessibilityHint = reason
        reasonLabel.text = reason
        reasonLabel.isHidden = reason == nil
    }

    /// For the screenshot script.
    func prefill(_ text: String) { field.text = text; let old = model.destination; model.destination = text; model.destinationChanged(old: old, new: text) }

    private func submit() {
        Task {
            if await model.submit() { dismiss(animated: true) }
        }
    }
}
