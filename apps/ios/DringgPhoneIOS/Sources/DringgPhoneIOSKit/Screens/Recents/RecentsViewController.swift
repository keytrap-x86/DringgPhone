import DringgAppCore
import DringgKit
import UIKit

/// One history row (shared `HistoryRowPresentation`): direction icon (missed in the error colour, with the word "Missed"),
/// name, address or note, account and time, talk time, lock for SRTP.
@MainActor
final class HistoryCell: UITableViewCell {
    static let id = "history"
    private let avatar = MonogramAvatarView(size: 38, style: .tinted)
    private let directionIcon = UIImageView()
    private let title = UILabel.dg(.body, color: DGLiquidPalette.inkPrimary)
    private let subtitle = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private let meta = UILabel.dg(.caption, color: DGLiquidPalette.inkTertiary)
    private let duration = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary, lines: 1)
    private let lock = UIImageView(image: UIImage(systemName: "lock.fill"))

    override init(style: UITableViewCell.CellStyle, reuseIdentifier: String?) {
        super.init(style: style, reuseIdentifier: reuseIdentifier)
        backgroundColor = DGLiquidPalette.card
        title.font = UIFontMetrics(forTextStyle: .body).scaledFont(for: UIFont.systemFont(ofSize: 16, weight: .semibold))
        directionIcon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: 11, weight: .medium)
        directionIcon.setContentHuggingPriority(.required, for: .horizontal)
        directionIcon.setContentCompressionResistancePriority(.required, for: .horizontal)
        duration.font = DGFont.tabular(.caption)
        duration.textColor = DGLiquidPalette.inkSecondary
        duration.setContentCompressionResistancePriority(.required, for: .horizontal)
        lock.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: 11, weight: .semibold)
        lock.tintColor = DGLiquidPalette.okText

        let detailRow = UIStackView(arrangedSubviews: [directionIcon, subtitle])
        detailRow.axis = .horizontal
        detailRow.alignment = .center
        detailRow.spacing = 4

        let texts = UIStackView(arrangedSubviews: [title, detailRow, meta])
        texts.axis = .vertical
        texts.spacing = 2
        subtitle.textColor = DGLiquidPalette.inkSecondary
        meta.textColor = DGLiquidPalette.inkTertiary

        let trailing = UIStackView(arrangedSubviews: [duration, lock])
        trailing.axis = .vertical
        trailing.alignment = .trailing
        trailing.spacing = DGSpace.s1
        let row = UIStackView(arrangedSubviews: [avatar, texts, trailing])
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = DGSpace.s3
        contentView.addSubview(row)
        row.translatesAutoresizingMaskIntoConstraints = false
        let m = contentView.layoutMarginsGuide
        NSLayoutConstraint.activate([
            row.leadingAnchor.constraint(equalTo: m.leadingAnchor), row.trailingAnchor.constraint(equalTo: m.trailingAnchor),
            row.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 11),
            row.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -11),
            contentView.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.row + 8),
        ])
        isAccessibilityElement = true
        accessibilityTraits = .button
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    func apply(_ r: HistoryRowPresentation) {
        avatar.configure(name: r.title, missed: r.isMissed)
        directionIcon.image = UIImage(systemName: r.symbol)
        directionIcon.tintColor = r.isMissed ? DGLiquidPalette.missedText : DGLiquidPalette.inkSecondary
        title.text = r.title
        title.textColor = r.isMissed ? DGLiquidPalette.missedText : DGLiquidPalette.inkPrimary
        let second = [r.isMissed || r.kind == .notAnswered ? r.label : nil, r.note ?? r.subtitle].compactMap { $0 }
        subtitle.text = second.isEmpty ? r.label : second.joined(separator: " \u{00B7} ")
        meta.text = [r.accountLabel, r.timeText].compactMap { $0 }.joined(separator: " \u{00B7} ")
        duration.text = r.durationText
        duration.isHidden = r.durationText == nil
        lock.isHidden = !r.srtp
        accessibilityLabel = r.accessibilityLabel
        accessibilityHint = r.canCallBack ? L("Calls back.") : nil
    }
}

/// Recents tab: the core's call history through the shared `HistoryModel` (re-read on `historyChanged`, paged). Tap = call back
/// through CallKit with the shared account rule; swipe to delete; Clear asks first. Empty and no-database states explain
/// themselves.
@MainActor
final class RecentsViewController: UITableViewController {
    private let env: AppEnvironment
    private var observation: ObservationLoop?
    private var rows: [HistoryRowPresentation] = []
    private let skeletonView = HistorySkeletonView()
    private let emptyStateView = EmptyStateView()
    private var callingBack = false

    init(env: AppEnvironment) {
        self.env = env
        super.init(style: .insetGrouped)
        title = L("History")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        tableView.register(HistoryCell.self, forCellReuseIdentifier: HistoryCell.id)
        tableView.backgroundColor = DGLiquidPalette.canvas
        tableView.separatorColor = DGLiquidPalette.hairline
        tableView.separatorInsetReference = .fromAutomaticInsets
        tableView.separatorInset = UIEdgeInsets(top: 0, left: 38 + DGSpace.s3, bottom: 0, right: 0)
        tableView.rowHeight = UITableView.automaticDimension
        tableView.estimatedRowHeight = DGMobile.row + 16
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: L("Clear"), primaryAction: UIAction { [weak self] _ in self?.confirmClear() })
        observation = ObservationLoop { [weak self] in self?.render() }
        Task { await env.history.reload() }
    }

    private func render() {
        let h = env.history
        _ = env.store.persistence   // re-render when the engine reports its database
        let new = h.rows
        if new != rows {
            rows = new
            tableView.reloadData()
        }
        if let reason = h.unavailableReason, env.store.persistence != .unknown {
            emptyStateView.apply(symbol: "exclamationmark.triangle", title: reason)
            tableView.backgroundView = emptyStateView
        } else if !h.loaded {
            tableView.backgroundView = skeletonView
        } else if rows.isEmpty {
            emptyStateView.apply(
                symbol: "clock",
                title: L("No calls yet"),
                body: L("Calls you make and receive appear here."),
                actions: [
                    EmptyStateView.Action(title: L("Open Keypad"), primary: true) { [weak self] in
                        self?.env.navigation.tab = .phone
                    }
                ]
            )
            tableView.backgroundView = emptyStateView
        } else {
            tableView.backgroundView = nil
        }
        navigationItem.rightBarButtonItem?.isEnabled = !rows.isEmpty
        if let e = h.error {
            h.dismissError()
            showError(e)
        }
    }

    private func confirmClear() {
        let a = UIAlertController(title: L("Clear all recent calls?"), message: L("This removes the whole call history from this iPhone."),
                                  preferredStyle: .actionSheet)
        a.addAction(UIAlertAction(title: L("Clear All"), style: .destructive) { [weak self] _ in
            guard let self else { return }
            Task { await self.env.history.clear() }
        })
        a.addAction(UIAlertAction(title: L("Cancel"), style: .cancel))
        a.popoverPresentationController?.barButtonItem = navigationItem.rightBarButtonItem
        present(a, animated: true)
    }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { rows.count }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: HistoryCell.id, for: indexPath) as! HistoryCell
        cell.apply(rows[indexPath.row])
        return cell
    }

    override func tableView(_ tableView: UITableView, willDisplay cell: UITableViewCell, forRowAt indexPath: IndexPath) {
        let id = rows[indexPath.row].id
        Task { await env.history.loadMoreIfNeeded(after: id) }
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        guard let entry = env.history.entry(id: rows[indexPath.row].id), rows[indexPath.row].canCallBack else { return }
        callBack(entry)
    }

    override func tableView(_ tableView: UITableView, trailingSwipeActionsConfigurationForRowAt indexPath: IndexPath) -> UISwipeActionsConfiguration? {
        let id = rows[indexPath.row].id
        let delete = UIContextualAction(style: .destructive, title: L("Delete")) { [weak self] _, _, done in
            guard let self else { done(false); return }
            Task { await self.env.history.delete(id); done(true) }
        }
        return UISwipeActionsConfiguration(actions: [delete])
    }

    override func tableView(_ tableView: UITableView, contextMenuConfigurationForRowAt indexPath: IndexPath, point: CGPoint) -> UIContextMenuConfiguration? {
        let r = rows[indexPath.row]
        return UIContextMenuConfiguration(actionProvider: { [weak self] _ in
            var items: [UIMenuElement] = []
            if r.canCallBack, let e = self?.env.history.entry(id: r.id) {
                items.append(UIAction(title: L("Call Back"), image: UIImage(systemName: "phone")) { _ in self?.callBack(e) })
            }
            if let copy = r.copyText {
                items.append(UIAction(title: L("Copy Number or Address"), image: UIImage(systemName: "doc.on.doc")) { [weak self] _ in
                    self?.copyNumberOrAddress(copy)
                })
            }
            items.append(UIAction(title: L("Delete"), image: UIImage(systemName: "trash"), attributes: .destructive) { _ in
                guard let self else { return }
                Task { await self.env.history.delete(r.id) }
            })
            return UIMenu(children: items)
        })
    }

    /// Copies a number or SIP address to the pasteboard and shows a toast (which announces to VoiceOver).
    func copyNumberOrAddress(_ text: String) {
        UIPasteboard.general.string = text
        ToastBannerView.show(in: self, message: L("Number copied"))
    }

    /// Same rules as the shared call back (`HistoryModel.callBackDisabledReason` / `accountForCallBack`), placed through CallKit.
    private func callBack(_ e: HistoryEntry) {
        guard !callingBack else { return }
        if let reason = env.history.callBackDisabledReason(e) {
            showError(PresentableError(title: L("Call back failed"), detail: reason))
            return
        }
        let s = env.store.state
        switch HistoryModel.accountForCallBack(accountUUID: e.accountUUID, profiles: s.profiles, dialable: s.dialableProfiles) {
        case .failure(let err): showError(err)
        case .success(let profile):
            callingBack = true
            Task {
                if let err = await env.placeCall(profile: profile, to: DialInput.destination(from: e.remoteURI)) { showError(err) }
                callingBack = false
            }
        }
    }
}
