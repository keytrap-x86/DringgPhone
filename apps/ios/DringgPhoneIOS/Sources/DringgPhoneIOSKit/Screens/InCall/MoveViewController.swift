import DringgAppCore
import DringgKit
import UIKit

/// "Move to device" sheet (shared `HandoffPresentation`), in the style of the transfer sheet: the other devices of the
/// call's account with checkmarks (online first, offline disabled, a single online device preselected), the hint, the
/// reason when Ring is not possible, and Ring. The progress then shows in the handoff banner, which outlives the call.
@MainActor
final class MoveViewController: UITableViewController {
    private let env: AppEnvironment
    private let call: CallID
    private var choices: [HandoffPresentation.MoveChoice] = []
    private var selected: Set<String> = []
    private var initialised = false
    private var observation: ObservationLoop?
    private var ringItem: UIBarButtonItem!
    private let footer = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private let errorLabel = UILabel.dg(.caption, color: DGLiquidPalette.missedText)
    private var sending = false
    /// While the sheet is open its account's devices are refreshed (the client allows one fetch every 5 s).
    private nonisolated(unsafe) var peersTimer: Timer?

    init(env: AppEnvironment, call: CallID) {
        self.env = env
        self.call = call
        super.init(style: .insetGrouped)
        let name = env.displayState.calls[call].map { RemoteParty.name(from: $0.remoteURI) } ?? RemoteParty.unknown
        title = HandoffPresentation.panelTitle(name: NotificationText.sanitize(name))
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        peersTimer?.invalidate()
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = DGLiquidPalette.canvas
        tableView.backgroundColor = DGLiquidPalette.canvas
        tableView.separatorColor = DGLiquidPalette.hairline
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "device")
        navigationItem.leftBarButtonItem = UIBarButtonItem(systemItem: .cancel, primaryAction: UIAction { [weak self] _ in self?.dismiss(animated: true) })
        ringItem = UIBarButtonItem(title: HandoffPresentation.ringLabel, primaryAction: UIAction { [weak self] _ in self?.ring() })
        ringItem.style = .done
        navigationItem.rightBarButtonItem = ringItem
        let hint = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
        hint.text = HandoffPresentation.panelHint
        let header = UIStackView(arrangedSubviews: [hint, errorLabel])
        header.axis = .vertical
        header.spacing = DGSpace.s2
        header.isLayoutMarginsRelativeArrangement = true
        header.directionalLayoutMargins = NSDirectionalEdgeInsets(top: DGSpace.s3, leading: DGSpace.s4, bottom: DGSpace.s3, trailing: DGSpace.s4)
        header.frame.size.height = 80
        tableView.tableHeaderView = header
        errorLabel.isHidden = true
        observation = ObservationLoop { [weak self] in self?.render() }
        env.store.handoff.refreshPeers(for: call)
        peersTimer = Timer.scheduledTimer(withTimeInterval: 5, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.env.store.handoff.refreshPeers(for: self.call)
            }
        }
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        if isBeingDismissed || navigationController?.isBeingDismissed == true { peersTimer?.invalidate(); peersTimer = nil }
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        // Self-sizing table header.
        guard let header = tableView.tableHeaderView else { return }
        let size = header.systemLayoutSizeFitting(CGSize(width: tableView.bounds.width, height: 0),
                                                  withHorizontalFittingPriority: .required, verticalFittingPriority: .fittingSizeLevel)
        if header.frame.height != size.height { header.frame.size.height = size.height; tableView.tableHeaderView = header }
    }

    private var availability: HandoffAvailability {
        _ = env.store.hostedGateway.handoffPeersRevision
        return env.store.handoff.availability(env.store.state, call: call)
    }

    private func render() {
        let a = availability
        let next = HandoffPresentation.moveChoices(a)
        if !initialised, !next.isEmpty { selected = HandoffPresentation.initialSelection(next); initialised = true }
        selected = selected.filter { id in next.contains { $0.id == id && $0.online } }
        if next != choices { choices = next; tableView.reloadData() } else { refreshChecks() }
        let targets = HandoffPresentation.targets(choices, selected: selected)
        let reason: String? = a.available ? (targets.isEmpty ? HandoffPresentation.refusalText(.invalidTargets) : nil)
                                          : HandoffPresentation.refusalText(a.reason)
        ringItem.isEnabled = reason == nil && !sending
        ringItem.accessibilityHint = reason
        // Loading, failed, nobody online, or the devices (with the reason Ring is disabled).
        let footerText = HandoffPresentation.sheetText(HandoffPresentation.sheetState(a)) ?? reason
        if footerText != footer.text {
            footer.text = footerText
            UIView.performWithoutAnimation { tableView.reloadSections([0], with: .none) }
        }
        // The call ended or is no longer movable for good: nothing to choose from.
        if env.store.state.calls[call] == nil { dismiss(animated: true) }
    }

    private func refreshChecks() {
        for cell in tableView.visibleCells {
            guard let ip = tableView.indexPath(for: cell), ip.row < choices.count else { continue }
            configure(cell, choices[ip.row])
        }
    }

    override func numberOfSections(in tableView: UITableView) -> Int { 1 }
    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { choices.count }
    override func tableView(_ tableView: UITableView, titleForHeaderInSection section: Int) -> String? { HandoffPresentation.devicesHeading }
    override func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? { footer.text }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: "device", for: indexPath)
        configure(cell, choices[indexPath.row])
        return cell
    }

    private func configure(_ cell: UITableViewCell, _ c: HandoffPresentation.MoveChoice) {
        var content = UIListContentConfiguration.subtitleCell()
        content.text = c.label
        content.secondaryText = c.kind
        content.image = UIImage(systemName: c.isPhone ? "iphone" : "desktopcomputer")
        content.textProperties.color = c.online ? DGLiquidPalette.inkPrimary : DGLiquidPalette.inkTertiary
        content.secondaryTextProperties.color = DGLiquidPalette.inkSecondary
        content.imageProperties.tintColor = c.online ? DGLiquidPalette.accent : DGLiquidPalette.inkTertiary
        cell.backgroundColor = DGLiquidPalette.card
        cell.contentConfiguration = content
        let on = selected.contains(c.id)
        cell.accessoryType = on ? .checkmark : .none
        cell.selectionStyle = c.online ? .default : .none
        cell.accessibilityTraits = c.online ? (on ? [.button, .selected] : .button) : [.button, .notEnabled]
    }

    override func tableView(_ tableView: UITableView, willSelectRowAt indexPath: IndexPath) -> IndexPath? {
        choices[indexPath.row].online ? indexPath : nil
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        let id = choices[indexPath.row].id
        if selected.contains(id) { selected.remove(id) } else { selected.insert(id) }
        render()
    }

    private func ring() {
        let targets = HandoffPresentation.targets(choices, selected: selected)
        guard !targets.isEmpty, !sending else { return }
        sending = true
        render()
        let handoff = env.store.handoff
        let call = self.call
        Task { [weak self] in
            let r = await handoff.begin(call, targets: targets)
            guard let self else { return }
            self.sending = false
            switch r {
            case .success: self.dismiss(animated: true)
            case .failure(let e):
                self.errorLabel.text = e.detail
                self.errorLabel.isHidden = false
                self.render()
            }
        }
    }
}
