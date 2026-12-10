import DringgAppCore
import DringgKit
import UIKit

/// Blind / supervised transfer sheet (shared `TransferSheetModel`): mode picker, inline contact search with grouped
/// multi-number selection, manual destination input, and core error feedback.
@MainActor
final class TransferViewController: UIViewController {
    private let model: TransferSheetModel
    private let modeControl = UISegmentedControl(items: [L("Blind transfer"), L("Supervised transfer")])
    private let explainLabel = UILabel.dg(.caption, color: DGColor.textSecondary)
    private let contactsNotice = NoticeView()
    private let searchField = FormTextField(placeholder: L("Search contacts"))
    private let emptyContactsLabel = UILabel.dg(.caption, color: DGColor.textSecondary)
    private let contactsCard = UIView()
    private let contactsStack = UIStackView()
    private let truncatedLabel = UILabel.dg(.caption, color: DGColor.textSecondary)
    private let field = FormTextField(placeholder: L("Number or SIP address"))
    private let errorLabel = UILabel.dg(.caption, color: DGColor.stateError)
    private let reasonLabel = UILabel.dg(.caption, color: DGColor.textSecondary)
    private var transferButton: UIButton!
    private var observation: ObservationLoop?
    private var lastContactsSignature = ""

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

        modeControl.selectedSegmentIndex = model.mode == .supervised ? 1 : 0
        modeControl.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.model.mode = self.modeControl.selectedSegmentIndex == 1 ? .supervised : .blind
        }, for: .valueChanged)

        contactsNotice.isHidden = true

        searchField.autocorrectionType = .no
        searchField.returnKeyType = .search
        searchField.accessibilityLabel = L("Search contacts")
        searchField.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.model.contactQuery = self.searchField.text ?? ""
        }, for: .editingChanged)

        emptyContactsLabel.text = L("No matching contacts.")
        emptyContactsLabel.isHidden = true

        contactsCard.backgroundColor = .dg(DGColor.surface)
        contactsCard.layer.cornerRadius = DGRadius.lg
        contactsCard.layer.borderWidth = 1
        contactsCard.layer.borderColor = UIColor.dg(DGColor.borderSubtle).cgColor
        contactsCard.clipsToBounds = true
        contactsStack.axis = .vertical
        contactsStack.spacing = 0
        contactsCard.addSubview(contactsStack)
        contactsStack.pin(to: contactsCard)

        truncatedLabel.text = L("Type more to narrow the list.")
        truncatedLabel.isHidden = true

        field.keyboardType = .emailAddress   // numbers and SIP addresses
        field.returnKeyType = .go
        field.accessibilityLabel = L("Transfer to")
        field.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            let old = model.destination
            model.destination = field.text ?? ""
            model.destinationChanged(old: old, new: model.destination)
        }, for: .editingChanged)
        field.addAction(UIAction { [weak self] _ in self?.submit() }, for: .editingDidEndOnExit)

        var cfg = UIButton.Configuration.filled()
        cfg.title = L("Transfer")
        cfg.image = UIImage(systemName: "arrow.turn.up.right")
        cfg.imagePadding = DGSpace.s2
        cfg.cornerStyle = .capsule
        cfg.baseBackgroundColor = .dg(DGColor.accent)
        cfg.baseForegroundColor = .dg(DGColor.onAccent)
        transferButton = UIButton(configuration: cfg, primaryAction: UIAction { [weak self] _ in self?.submit() })
        transferButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true

        let stack = UIStackView(arrangedSubviews: [
            heading, modeControl, explainLabel, contactsNotice, searchField, emptyContactsLabel, contactsCard, truncatedLabel,
            field, errorLabel, transferButton, reasonLabel,
        ])
        stack.axis = .vertical
        stack.spacing = DGSpace.s3
        let scroll = UIScrollView()
        scroll.keyboardDismissMode = .interactive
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
        Task { [weak self] in await self?.model.loadContactsIfNeeded() }
        if !model.hasContacts { field.becomeFirstResponder() }
    }

    private func render() {
        let modeIdx = model.mode == .supervised ? 1 : 0
        if modeControl.selectedSegmentIndex != modeIdx { modeControl.selectedSegmentIndex = modeIdx }
        modeControl.isEnabled = !model.submitting
        explainLabel.text = model.mode == .supervised
            ? L("Supervised transfer: Places \(model.remoteName) on hold and calls the person you choose so you can speak with them first.")
            : L("Blind transfer: \(model.remoteName) is asked to call this number, and you leave the call. Hold the call first if they should not hear the hand-over.")

        if let cErr = model.contactsError {
            contactsNotice.apply(kind: .warn, text: cErr.title, detail: cErr.detail)
            contactsNotice.isHidden = false
        } else {
            contactsNotice.isHidden = true
        }

        let hasContacts = model.hasContacts
        searchField.isHidden = !hasContacts
        searchField.isEnabled = !model.submitting
        if searchField.text != model.contactQuery { searchField.text = model.contactQuery }

        let choices = hasContacts ? model.contactChoices : []
        emptyContactsLabel.isHidden = !hasContacts || !choices.isEmpty
        contactsCard.isHidden = !hasContacts || choices.isEmpty
        truncatedLabel.isHidden = !hasContacts || !model.contactChoicesTruncated
        renderContacts(choices)

        if field.text != model.destination { field.text = model.destination }
        field.isEnabled = !model.submitting
        errorLabel.text = model.error.map { "\($0.title): \($0.detail)" }
        errorLabel.isHidden = model.error == nil

        var cfg = transferButton.configuration ?? .filled()
        if model.submitting {
            cfg.title = L("Starting\u{2026}")
            cfg.image = nil
        } else if model.mode == .supervised {
            cfg.title = L("Call to consult")
            cfg.image = UIImage(systemName: "phone.arrow.up.right")
        } else {
            cfg.title = L("Transfer")
            cfg.image = UIImage(systemName: "arrow.turn.up.right")
        }
        transferButton.configuration = cfg

        let reason = model.disabledReason
        transferButton.isEnabled = reason == nil
        transferButton.accessibilityHint = reason
        reasonLabel.text = reason
        reasonLabel.isHidden = reason == nil
    }

    private func renderContacts(_ choices: [TransferContact]) {
        let sig = "\(model.submitting)|\(model.selectedContact?.id.uuidString ?? "")|\(model.selectedNumberID?.uuidString ?? "")|" +
            choices.map { "\($0.id.uuidString):\($0.numbers.count)" }.joined(separator: ",")
        guard sig != lastContactsSignature else { return }
        lastContactsSignature = sig

        contactsStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        for (idx, person) in choices.enumerated() {
            let isSelected = model.selectedContact?.id == person.id
            let row = makeContactRow(person, isSelected: isSelected)
            contactsStack.addArrangedSubview(row)
            if idx < choices.count - 1 {
                let divider = UIView()
                divider.backgroundColor = .dg(DGColor.borderSubtle)
                divider.heightAnchor.constraint(equalToConstant: 1).isActive = true
                contactsStack.addArrangedSubview(divider)
            }
        }
    }

    private func makeContactRow(_ person: TransferContact, isSelected: Bool) -> UIView {
        let container = UIView()
        container.backgroundColor = isSelected ? UIColor.dg(DGColor.accentSubtle).withAlphaComponent(0.45) : .dg(DGColor.surface)

        let displayName = NotificationText.sanitize(person.name)
        let avatar = UILabel()
        avatar.text = Self.initials(from: displayName)
        avatar.font = DGFont.font(.label)
        avatar.textAlignment = .center
        avatar.textColor = .dg(DGColor.accent)
        avatar.backgroundColor = .dg(DGColor.accentSubtle)
        avatar.layer.cornerRadius = 17
        avatar.clipsToBounds = true
        NSLayoutConstraint.activate([
            avatar.widthAnchor.constraint(equalToConstant: 34),
            avatar.heightAnchor.constraint(equalToConstant: 34),
        ])

        let nameLabel = UILabel.dg(.body, lines: 1)
        nameLabel.text = displayName
        nameLabel.lineBreakMode = .byTruncatingTail

        let textStack = UIStackView(arrangedSubviews: [nameLabel])
        textStack.axis = .vertical
        textStack.spacing = 2
        if !person.needsNumberChoice, let only = person.numbers.first {
            let sub = UILabel.dg(.caption, color: DGColor.textSecondary, lines: 1)
            sub.text = TransferContact.numberLabel(only)
            sub.lineBreakMode = .byTruncatingTail
            textStack.addArrangedSubview(sub)
        }

        let headerRow = UIStackView(arrangedSubviews: [avatar, textStack])
        headerRow.axis = .horizontal
        headerRow.alignment = .center
        headerRow.spacing = DGSpace.s2

        if isSelected && !person.needsNumberChoice {
            let check = UIImageView(image: UIImage(systemName: "checkmark.circle.fill"))
            check.tintColor = .dg(DGColor.accent)
            check.setContentHuggingPriority(.required, for: .horizontal)
            headerRow.addArrangedSubview(check)
        }

        let tapButton = UIButton(type: .custom)
        tapButton.isEnabled = !model.submitting
        tapButton.accessibilityLabel = displayName
        tapButton.accessibilityTraits = isSelected ? [.button, .selected] : [.button]
        tapButton.addAction(UIAction { [weak self] _ in
            self?.model.selectContact(isSelected ? nil : person.id)
        }, for: .touchUpInside)

        let headerHost = UIView()
        headerHost.addSubview(headerRow)
        headerRow.pin(to: headerHost)
        headerHost.addSubview(tapButton)
        tapButton.pin(to: headerHost)

        let vStack = UIStackView(arrangedSubviews: [headerHost])
        vStack.axis = .vertical
        vStack.spacing = DGSpace.s2

        if isSelected && person.needsNumberChoice {
            let pills = UIStackView()
            pills.axis = .vertical
            pills.alignment = .leading
            pills.spacing = DGSpace.s1
            for entry in person.numbers {
                let chosen = model.selectedNumberID == entry.id
                var pCfg: UIButton.Configuration = chosen ? .filled() : .gray()
                pCfg.title = TransferContact.numberLabel(entry)
                pCfg.cornerStyle = .capsule
                pCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 12, bottom: 6, trailing: 12)
                if chosen {
                    pCfg.image = UIImage(systemName: "checkmark.circle.fill")
                    pCfg.imagePadding = DGSpace.s1
                    pCfg.baseBackgroundColor = .dg(DGColor.accent)
                    pCfg.baseForegroundColor = .dg(DGColor.onAccent)
                }
                let pill = UIButton(configuration: pCfg, primaryAction: UIAction { [weak self] _ in
                    self?.model.selectNumber(entry.id)
                })
                pill.isEnabled = !model.submitting
                pill.accessibilityTraits = chosen ? [.button, .selected] : [.button]
                pills.addArrangedSubview(pill)
            }
            let pillsContainer = UIView()
            pillsContainer.addSubview(pills)
            pills.pin(to: pillsContainer, insets: NSDirectionalEdgeInsets(top: 0, leading: 42, bottom: 0, trailing: 0))
            vStack.addArrangedSubview(pillsContainer)
        }

        container.addSubview(vStack)
        vStack.pin(to: container, insets: NSDirectionalEdgeInsets(top: DGSpace.s2, leading: DGSpace.s3, bottom: DGSpace.s2, trailing: DGSpace.s3))
        return container
    }

    private static func initials(from name: String) -> String {
        let parts = name.split(whereSeparator: \.isWhitespace).prefix(2)
        let chars = parts.compactMap { $0.first.map { String($0).uppercased() } }.joined()
        return chars.isEmpty ? "?" : chars
    }

    /// For the screenshot script.
    func prefill(_ text: String) { field.text = text; let old = model.destination; model.destination = text; model.destinationChanged(old: old, new: text) }

    private func submit() {
        Task {
            if await model.submit() { dismiss(animated: true) }
        }
    }
}
