import DringgAppCore
import DringgKit
import Network
import UIKit

/// `NWPathMonitor` for the diagnostics screen only (started while it is open). The shared network snapshot has no
/// constrained/expensive flags, so this one keeps its own `NetworkSummary` (no addresses or names).
@MainActor
final class DiagnosticsPathObserver {
    private var monitor: NWPathMonitor?
    private(set) var summary: NetworkSummary?
    var onChange: (() -> Void)?

    func start() {
        guard monitor == nil else { return }
        let m = NWPathMonitor()
        m.pathUpdateHandler = { [weak self] path in
            let s = NetworkSummary(path)
            Task { @MainActor in self?.summary = s; self?.onChange?() }
        }
        m.start(queue: DispatchQueue(label: "org.dringg.phone.diagnostics-path", qos: .utility))
        monitor = m
    }

    func stop() { monitor?.cancel(); monitor = nil }
}

/// Settings > Diagnostics: engine log level for the next launch, network summary, account registration lines, the last ~1000
/// engine log lines (live while the screen is open), Copy and Share of the same text.
@MainActor
final class DiagnosticsViewController: UIViewController {
    private let env: AppEnvironment
    private let path = DiagnosticsPathObserver()
    private var observation: ObservationLoop?
    private var timer: Timer?
    private var shownTotal = -1
    private let levelControl = UISegmentedControl(items: DiagnosticsLogLevel.allCases.map(\.title))
    private let levelNote = UILabel.dg(.caption, color: DGColor.textSecondary)
    private let networkLabel = UILabel.dg(.caption)
    private let accountsLabel = UILabel.dg(.caption)
    private let pushLabel = UILabel.dg(.caption)
    private let logView = UITextView()

    init(env: AppEnvironment) {
        self.env = env
        super.init(nibName: nil, bundle: nil)
        title = L("Diagnostics")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .dg(DGColor.bg)
        navigationItem.largeTitleDisplayMode = .never
        let share = UIBarButtonItem(image: UIImage(systemName: "square.and.arrow.up"), primaryAction: UIAction { [weak self] _ in self?.share() })
        share.accessibilityLabel = L("Share diagnostics")
        let copy = UIBarButtonItem(image: UIImage(systemName: "doc.on.doc"), primaryAction: UIAction { [weak self] _ in self?.copyReport() })
        copy.accessibilityLabel = L("Copy diagnostics")
        navigationItem.rightBarButtonItems = [share, copy]

        levelControl.selectedSegmentIndex = DiagnosticsLogLevel.allCases.firstIndex(of: DiagnosticsLogLevel.stored(.standard)) ?? 0
        levelControl.accessibilityLabel = L("Engine log level from the next launch")
        levelControl.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            DiagnosticsLogLevel.store(DiagnosticsLogLevel.allCases[levelControl.selectedSegmentIndex], .standard)
            renderLevelNote()
        }, for: .valueChanged)
        levelControl.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget - 12).isActive = true

        func heading(_ t: String) -> UILabel { let l = UILabel.dg(.label, color: DGColor.textSecondary); l.text = t.uppercased(); return l }
        logView.isEditable = false
        logView.isScrollEnabled = true
        logView.font = UIFontMetrics(forTextStyle: .caption2).scaledFont(for: .monospacedSystemFont(ofSize: 11, weight: .regular))
        logView.adjustsFontForContentSizeCategory = true
        logView.backgroundColor = .dg(DGColor.surfaceSunken)
        logView.textColor = .dg(DGColor.text)
        logView.layer.cornerRadius = DGRadius.lg
        logView.textContainerInset = UIEdgeInsets(top: 8, left: 6, bottom: 8, right: 6)
        logView.accessibilityLabel = L("Engine log")

        let logNote = UILabel.dg(.caption, color: DGColor.textSecondary)
        logNote.text = L("Kept in memory only (last 1000 lines). Passwords are never logged, but the log shows server and local network addresses: share it only with people you trust.")
        let top = UIStackView(arrangedSubviews: [heading(L("Engine log level")), levelControl, levelNote,
                                                 heading(L("Network")), networkLabel, heading(L("Accounts")), accountsLabel,
                                                 heading(L("Push")), pushLabel, heading(L("Engine log")), logNote])
        top.axis = .vertical
        top.spacing = DGSpace.s2
        for h in [2, 4, 6, 8] { top.setCustomSpacing(DGSpace.s4, after: top.arrangedSubviews[h]) }
        top.setCustomSpacing(DGSpace.s4, after: levelNote)
        let stack = UIStackView(arrangedSubviews: [top, logView])
        stack.axis = .vertical
        stack.spacing = DGSpace.s2
        view.addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        let safe = view.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            stack.topAnchor.constraint(equalTo: safe.topAnchor, constant: DGSpace.s3),
            stack.bottomAnchor.constraint(equalTo: safe.bottomAnchor, constant: -DGSpace.s3),
            stack.leadingAnchor.constraint(equalTo: view.readableContentGuide.leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: view.readableContentGuide.trailingAnchor),
            logView.heightAnchor.constraint(greaterThanOrEqualToConstant: 160),
        ])
        top.setContentCompressionResistancePriority(.defaultHigh, for: .vertical)
        logView.setContentHuggingPriority(.defaultLow, for: .vertical)
        renderLevelNote()
        path.onChange = { [weak self] in self?.renderSummary() }
        observation = ObservationLoop { [weak self] in self?.renderSummary() }
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        path.start()
        renderLog()
        timer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in MainActor.assumeIsolated { self?.renderLog() } }
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        timer?.invalidate(); timer = nil
        path.stop()
    }

    private func renderLevelNote() {
        let next = DiagnosticsLogLevel.allCases[levelControl.selectedSegmentIndex]
        var t = L("This launch: \(env.launchLogLevel.title). The level applies from the next launch of Dringg Phone.")
        if next == .trace { t = L("This launch: \(env.launchLogLevel.title). The level applies from the next launch of Dringg Phone. Trace is very verbose and temporary: it is used for one launch, then the level returns to Info.") }
        levelNote.text = t
    }

    private func renderSummary() {
        networkLabel.text = path.summary?.text ?? L("Network: checking\u{2026}")
        let lines = DiagnosticsReport.accounts(env.store.state).map(DiagnosticsReport.accountText)
        accountsLabel.text = lines.isEmpty ? L("No accounts.") : lines.joined(separator: "\n")
        pushLabel.text = pushLines().joined(separator: "\n")
    }

    private func pushLines() -> [String] {
        let b = env.backgroundCalls
        return DiagnosticsReport.pushLines(enabled: b.settings.enabled, tokenPresent: b.token != nil,
                                           diagnostics: env.callKit.push.diagnostics, now: Date())
    }

    private func renderLog() {
        let total = env.engineLog.total
        guard total != shownTotal else { return }
        let isFirstLoad = shownTotal < 0
        shownTotal = total
        let lines = env.engineLog.lines()
        let atBottom = logView.contentOffset.y + logView.bounds.height >= logView.contentSize.height - 40
        logView.text = lines.isEmpty ? L("No engine log lines yet.") : DiagnosticsReport.logText(lines)
        if atBottom || isFirstLoad { logView.scrollRangeToVisible(NSRange(location: max(0, (logView.text as NSString).length - 1), length: 1)) }
    }

    private func reportText() -> String {
        let info = Bundle.main.infoDictionary
        let app = "\(info?["CFBundleShortVersionString"] as? String ?? "?") (\(info?["CFBundleVersion"] as? String ?? "?"))"
        let system = "\(UIDevice.current.systemName) \(UIDevice.current.systemVersion), \(UIDevice.current.model)"
        let engine: String
        switch env.store.state.engine {
        case .starting: engine = "starting"
        case .running: engine = "running, \(env.store.tlsStatus.isAvailable ? "TLS available" : "TLS unavailable"), history \(env.store.persistence.isEnabled ? "on" : "off")"
        case .failed(let e): engine = "failed: \(e.detail)"
        case .stopped: engine = "stopped"
        }
        return DiagnosticsReport.make(app: app, system: system, engine: engine, logLevel: env.launchLogLevel.title,
                                      network: path.summary, accounts: DiagnosticsReport.accounts(env.store.state), push: pushLines(),
                                      log: env.engineLog.lines())
    }

    private func copyReport() {
        UIPasteboard.general.string = reportText()
        UIAccessibility.post(notification: .announcement, argument: L("Diagnostics copied"))
    }

    private func share() {
        let vc = UIActivityViewController(activityItems: [reportText()], applicationActivities: nil)
        vc.popoverPresentationController?.barButtonItem = navigationItem.rightBarButtonItems?.first
        present(vc, animated: true)
    }
}
