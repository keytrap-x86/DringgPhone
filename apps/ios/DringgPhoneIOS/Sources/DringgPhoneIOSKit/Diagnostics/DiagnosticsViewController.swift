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
    private nonisolated(unsafe) var timer: Timer?
    private var shownTotal = -1
    private let levelControl = UISegmentedControl(items: DiagnosticsLogLevel.allCases.map(\.title))
    private let levelNote = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private let networkLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkPrimary)
    private let accountsLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkPrimary)
    private let pushLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkPrimary)
    private let logView = UITextView()

    init(env: AppEnvironment) {
        self.env = env
        super.init(nibName: nil, bundle: nil)
        title = L("Diagnostics")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        timer?.invalidate()
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = DGLiquidPalette.canvas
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
        levelControl.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true

        logView.isEditable = false
        logView.isScrollEnabled = true
        logView.font = UIFontMetrics(forTextStyle: .caption2).scaledFont(for: .monospacedSystemFont(ofSize: 11, weight: .regular))
        logView.adjustsFontForContentSizeCategory = true
        logView.backgroundColor = DGLiquidPalette.card
        logView.textColor = DGLiquidPalette.inkPrimary
        logView.layer.cornerRadius = 14
        logView.layer.cornerCurve = .continuous
        updateLogViewBorder()
        logView.textContainerInset = UIEdgeInsets(top: 8, left: 6, bottom: 8, right: 6)
        logView.accessibilityLabel = L("Engine log")

        let logNote = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
        logNote.text = L("Kept in memory only (last 1000 lines). Passwords are never logged, but the log shows server and local network addresses: share it only with people you trust.")
        let top = UIStackView(arrangedSubviews: [UILabel.dgSectionHeading(L("Engine log level")), levelControl, levelNote,
                                                 UILabel.dgSectionHeading(L("Network")), networkLabel, UILabel.dgSectionHeading(L("Accounts")), accountsLabel,
                                                 UILabel.dgSectionHeading(L("Push")), pushLabel, UILabel.dgSectionHeading(L("Engine log")), logNote])
        top.axis = .vertical
        top.spacing = DGSpace.s2
        for h in [2, 4, 6, 8] { top.setCustomSpacing(DGSpace.s4, after: top.arrangedSubviews[h]) }
        top.setCustomSpacing(DGSpace.s4, after: levelNote)
        let scrollStack = DGVerticalScrollStack(spacing: DGSpace.s2)
        scrollStack.stack.addArrangedSubview(top)
        scrollStack.stack.addArrangedSubview(logView)
        scrollStack.attach(to: view, topInset: DGSpace.s3, bottomInset: DGSpace.s3, fillSafeAreaHeight: true)
        NSLayoutConstraint.activate([
            logView.heightAnchor.constraint(greaterThanOrEqualToConstant: 160),
            logView.heightAnchor.constraint(equalToConstant: 160).withPriority(.defaultLow),
        ])
        top.setContentCompressionResistancePriority(.required, for: .vertical)
        logView.setContentHuggingPriority(.defaultLow, for: .vertical)
        renderLevelNote()
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: DiagnosticsViewController, _: UITraitCollection) in
            self.updateLogViewBorder()
        }
        path.onChange = { [weak self] in self?.renderSummary() }
        observation = ObservationLoop { [weak self] in self?.renderSummary() }
    }

    private func updateLogViewBorder() {
        let hc = traitCollection.accessibilityContrast == .high
        logView.layer.borderWidth = hc ? 1 : 0.5
        logView.layer.borderColor = (hc ? DGLiquidPalette.highContrastBorder : DGLiquidPalette.hairline)
            .resolvedColor(with: traitCollection).cgColor
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        path.start()
        renderLog()
        timer?.invalidate()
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
        ToastBannerView.show(in: self, message: L("Diagnostics copied"))
    }

    private func share() {
        let vc = UIActivityViewController(activityItems: [reportText()], applicationActivities: nil)
        vc.popoverPresentationController?.barButtonItem = navigationItem.rightBarButtonItems?.first
        present(vc, animated: true)
    }
}
