import DringgAppCore
import DringgKit
import UIKit

/// The status of this device's "Move to device" handoff (shared `HandoffPresentation.sourceNotice`): "Moving call…",
/// "Ringing <devices>…" with Cancel, then the outcome, which the model keeps 5 s. It lives OUTSIDE the parked call's
/// screen: the in-call screen goes away once the parked call ended (no call left), so the root container shows this
/// banner above the tabs; when the call screen is up (other calls, or the retrieve call brought it back) the call screen
/// shows the same view. Both render the same presentation, so they never disagree. Also shows a lost takeover's outcome
/// ("Taken on another device") for the few seconds it lingers.
@MainActor
final class HandoffBannerView: UIView {
    private let notice = NoticeView()
    private let spinner = UIActivityIndicatorView(style: .medium)
    private var lastAnnounced: String?
    var onError: (@MainActor (PresentableError) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        addSubview(notice)
        notice.pin(to: self)
        addSubview(spinner)
        spinner.translatesAutoresizingMaskIntoConstraints = false
        spinner.hidesWhenStopped = true
        NSLayoutConstraint.activate([
            spinner.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -DGSpace.s3),
            spinner.topAnchor.constraint(equalTo: topAnchor, constant: DGSpace.s3),
        ])
        isHidden = true
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    /// Renders the shared snapshot. Call it from an `ObservationLoop` (reads the observable handoff state).
    func render(_ env: AppEnvironment) {
        let handoff = env.store.handoff
        let snap = handoff.snapshot
        var text: String?
        if let src = snap.source {
            let n = HandoffPresentation.sourceNotice(src, inputs: handoff.inputs())
            let kind: NoticeView.Kind = switch n.kind {
            case .progress, .neutral: .info
            case .done, .back: .ok
            case .failed: .error
            }
            var actions: [(String, @MainActor () -> Void)] = []
            if n.canCancel {
                actions.append((HandoffPresentation.cancelLabel, { [weak self] in
                    Task { @MainActor in
                        if let r = await handoff.cancel() {
                            self?.onError?(PresentableError(title: HandoffPresentation.failedText, detail: HandoffPresentation.refusalText(r)))
                        }
                    }
                }))
            }
            notice.apply(kind: kind, text: n.title, detail: n.detail, symbol: n.kind == .progress ? "arrow.up.right.circle" : nil, actions: actions)
            notice.accessibilityHint = n.canCancel ? HandoffPresentation.cancelAccessibility : nil
            if n.busy { spinner.startAnimating() } else { spinner.stopAnimating() }
            text = n.title
        } else if let lost = snap.incoming.first(where: { $0.phase == .lost }) {
            let t = HandoffPresentation.takeOver(lost)
            notice.apply(kind: .info, text: t.outcome, detail: t.text)
            spinner.stopAnimating()
            text = t.outcome
        }
        isHidden = text == nil
        if let text, text != lastAnnounced, !isHidden, window != nil {
            UIAccessibility.post(notification: .announcement, argument: text)
        }
        lastAnnounced = text
    }
}

/// The takeover prompt of an incoming handoff on a TARGET, in the in-app incoming-call presentation ("Take over call from
/// <device>", the caller, Decline / Take over). iOS shows it only while the app is in the foreground (the realtime sync is
/// suspended in the background) and never reports it to CallKit: it is not a SIP call yet.
@MainActor
final class TakeOverView: UIView {
    private let label = UILabel.dg(.label, color: DGColor.textSecondary)
    private let name = UILabel.dg(.heading)
    private let address = UILabel.dg(.caption, color: DGColor.textSecondary)
    private let status = UILabel.dg(.caption, color: DGColor.textSecondary)
    private let declineButton = CircleButton(symbol: "phone.down.fill", title: HandoffPresentation.declineLabel, size: 72)
    private let takeButton = CircleButton(symbol: "arrow.down.right.circle.fill", title: nil, size: 72)
    private var currentID: String?
    private var announced: Set<String> = []
    var onAccept: (@MainActor (String) -> Void)?
    var onDecline: (@MainActor (String) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        for l in [label, name, address, status] { l.textAlignment = .center }
        name.lineBreakMode = .byWordWrapping
        declineButton.fill = DGColor.destructive; declineButton.iconColor = DGColor.onDestructive
        takeButton.fill = DGColor.stateOk; takeButton.iconColor = DGColor.onAccent
        declineButton.addAction(UIAction { [weak self] _ in if let id = self?.currentID { self?.onDecline?(id) } }, for: .touchUpInside)
        takeButton.addAction(UIAction { [weak self] _ in if let id = self?.currentID { self?.onAccept?(id) } }, for: .touchUpInside)
        let buttons = UIStackView(arrangedSubviews: [declineButton, takeButton])
        buttons.axis = .horizontal
        buttons.distribution = .fillEqually
        buttons.spacing = DGSpace.s8
        let stack = UIStackView(arrangedSubviews: [label, name, address, status, buttons])
        stack.axis = .vertical
        stack.spacing = DGSpace.s3
        stack.setCustomSpacing(DGSpace.s6, after: status)
        addSubview(stack)
        stack.pin(to: self, insets: NSDirectionalEdgeInsets(top: DGSpace.s4, leading: 0, bottom: DGSpace.s4, trailing: 0))
        isHidden = true
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    /// The first ringing (or claiming/connecting) incoming handoff; hidden when there is none.
    func render(_ snap: HandoffSnapshot) {
        let h = snap.ringing.first ?? snap.incoming.first { $0.phase == .claiming || $0.phase == .connecting }
        guard let h else { isHidden = true; currentID = nil; return }
        let t = HandoffPresentation.takeOver(h)
        currentID = h.id
        if t.ringing {
            label.text = t.label
            name.text = t.name
            address.text = t.address
            address.isHidden = t.address.isEmpty
            status.isHidden = true
            takeButton.setTitle(t.answerLabel)
            takeButton.accessibilityLabel = t.answerAccess
            declineButton.isHidden = false
            takeButton.isHidden = false
            if !announced.contains(h.id), window != nil {
                announced.insert(h.id)
                UIAccessibility.post(notification: .announcement, argument: t.announcement)
            }
        } else {
            status.text = t.text
            status.isHidden = false
            declineButton.isHidden = true
            takeButton.isHidden = true
        }
        isHidden = false
    }
}
