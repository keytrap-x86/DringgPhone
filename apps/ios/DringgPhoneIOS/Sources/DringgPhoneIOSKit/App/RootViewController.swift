import DringgAppCore
import UIKit

/// Main container: the tab bar (Phone, History, Contacts, Settings), the "return to call" bar while the call screen is put away, the
/// full-screen call screen whenever a call exists, and the store's error banner (as an alert).
@MainActor
final class RootViewController: UIViewController {
    private let env: AppEnvironment
    private let tabs = UITabBarController()
    private let returnBar = UIButton(type: .system)
    private let returnBarContainer = UIView()
    /// "Move to device": the source's status ("Ringing <devices>…", Cancel, the outcome) outlives the parked call and its
    /// call screen, so it lives here, above the tabs. The call screen shows the same banner while it is up.
    private let handoffBanner = HandoffBannerView()
    private var knownHandoffs: Set<String> = []
    private var observation: ObservationLoop?
    private var inCall: InCallViewController?
    private var knownCalls: Set<Int32> = []
    private var shownError: UUID?
    private var settingsNav: UINavigationController!
    private nonisolated(unsafe) var timer: Timer?
    private var bannerBox: UIView!

    init(env: AppEnvironment) {
        self.env = env
        super.init(nibName: nil, bundle: nil)
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        timer?.invalidate()
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = DGLiquidPalette.canvas
        let keypad = UINavigationController(rootViewController: KeypadViewController(env: env))
        keypad.tabBarItem = UITabBarItem(title: L("Phone"), image: UIImage(systemName: "circle.grid.3x3.fill"), tag: AppTab.phone.rawValue)
        let recents = UINavigationController(rootViewController: RecentsViewController(env: env))
        recents.tabBarItem = UITabBarItem(title: L("History"), image: UIImage(systemName: "clock.fill"), tag: AppTab.history.rawValue)
        let contacts = UINavigationController(rootViewController: ContactsViewController(env: env))
        contacts.tabBarItem = UITabBarItem(title: L("Contacts"), image: UIImage(systemName: "person.crop.circle.fill"), tag: AppTab.contacts.rawValue)
        settingsNav = UINavigationController(rootViewController: SettingsViewController(env: env))
        settingsNav.tabBarItem = UITabBarItem(title: L("Settings"), image: UIImage(systemName: "gearshape.fill"), tag: AppTab.settings.rawValue)
        applyLiquidChrome(navigationControllers: [keypad, recents, contacts, settingsNav])
        tabs.viewControllers = [keypad, recents, contacts, settingsNav]
        tabs.delegate = self
        addChild(tabs)

        returnBar.configuration = Self.returnBarConfiguration()
        returnBar.addAction(UIAction { [weak self] _ in self?.env.navigation.callScreenMinimized = false }, for: .primaryActionTriggered)
        returnBar.accessibilityHint = L("Shows the call screen")
        returnBar.layer.shadowOffset = CGSize(width: 0, height: 4)
        returnBar.layer.shadowRadius = 10
        updateReturnBarShadow()

        returnBarContainer.backgroundColor = DGLiquidPalette.canvas
        returnBarContainer.clipsToBounds = false
        returnBarContainer.layer.zPosition = 1
        returnBarContainer.addSubview(returnBar)
        returnBar.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            returnBar.leadingAnchor.constraint(equalTo: returnBarContainer.safeAreaLayoutGuide.leadingAnchor, constant: 16),
            returnBar.trailingAnchor.constraint(equalTo: returnBarContainer.safeAreaLayoutGuide.trailingAnchor, constant: -16),
            returnBar.topAnchor.constraint(equalTo: returnBarContainer.safeAreaLayoutGuide.topAnchor, constant: 6),
            returnBar.bottomAnchor.constraint(equalTo: returnBarContainer.bottomAnchor, constant: -10),
            returnBar.heightAnchor.constraint(greaterThanOrEqualToConstant: 44),
        ])

        handoffBanner.onError = { [weak self] e in self?.showError(e) }
        let bannerBox = UIView()
        bannerBox.addSubview(handoffBanner)
        handoffBanner.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            handoffBanner.leadingAnchor.constraint(equalTo: bannerBox.layoutMarginsGuide.leadingAnchor),
            handoffBanner.trailingAnchor.constraint(equalTo: bannerBox.layoutMarginsGuide.trailingAnchor),
            handoffBanner.topAnchor.constraint(equalTo: bannerBox.safeAreaLayoutGuide.topAnchor, constant: DGSpace.s2),
            handoffBanner.bottomAnchor.constraint(equalTo: bannerBox.bottomAnchor, constant: -DGSpace.s2),
        ])
        self.bannerBox = bannerBox
        let stack = UIStackView(arrangedSubviews: [returnBarContainer, bannerBox, tabs.view])
        stack.axis = .vertical
        stack.clipsToBounds = false
        view.addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: view.leadingAnchor), stack.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            stack.topAnchor.constraint(equalTo: view.topAnchor), stack.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
        tabs.didMove(toParent: self)
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: RootViewController, _: UITraitCollection) in
            self.updateReturnBarShadow()
        }
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    private func updateReturnBarShadow() {
        returnBar.layer.shadowColor = DGLiquidPalette.callGreen.resolvedColor(with: traitCollection).cgColor
        returnBar.layer.shadowOpacity = traitCollection.userInterfaceStyle == .dark ? 0.36 : 0.24
    }

    private func applyLiquidChrome(navigationControllers: [UINavigationController]) {
        let navAppearance = UINavigationBarAppearance()
        navAppearance.configureWithDefaultBackground()
        navAppearance.backgroundEffect = UIBlurEffect(style: .systemChromeMaterial)
        navAppearance.shadowColor = DGLiquidPalette.hairline

        let scrollEdge = UINavigationBarAppearance()
        scrollEdge.configureWithTransparentBackground()

        for nav in navigationControllers {
            nav.navigationBar.prefersLargeTitles = true
            nav.navigationBar.tintColor = DGLiquidPalette.accent
            nav.navigationBar.standardAppearance = navAppearance
            nav.navigationBar.compactAppearance = navAppearance
            nav.navigationBar.scrollEdgeAppearance = scrollEdge
        }

        let tabAppearance = UITabBarAppearance()
        tabAppearance.configureWithDefaultBackground()
        tabAppearance.backgroundEffect = UIBlurEffect(style: .systemChromeMaterial)
        tabAppearance.shadowColor = DGLiquidPalette.hairline
        for itemAppearance in [tabAppearance.stackedLayoutAppearance, tabAppearance.inlineLayoutAppearance, tabAppearance.compactInlineLayoutAppearance] {
            itemAppearance.selected.iconColor = DGLiquidPalette.accent
            itemAppearance.selected.titleTextAttributes = [.foregroundColor: DGLiquidPalette.accent]
            itemAppearance.normal.iconColor = DGLiquidPalette.inkSecondary
            itemAppearance.normal.titleTextAttributes = [.foregroundColor: DGLiquidPalette.inkSecondary]
        }
        tabs.tabBar.standardAppearance = tabAppearance
        tabs.tabBar.scrollEdgeAppearance = tabAppearance
        tabs.tabBar.tintColor = DGLiquidPalette.accent
        tabs.tabBar.unselectedItemTintColor = DGLiquidPalette.inkSecondary
    }

    static func returnBarConfiguration() -> UIButton.Configuration {
        var cfg = UIButton.Configuration.filled()
        cfg.baseBackgroundColor = DGLiquidPalette.callGreen
        cfg.baseForegroundColor = DGLiquidPalette.onCallGreen
        cfg.cornerStyle = .capsule
        cfg.contentInsets = NSDirectionalEdgeInsets(top: 10, leading: 16, bottom: 10, trailing: 16)
        cfg.image = UIImage(systemName: "phone.fill")
        cfg.imagePadding = DGSpace.s2
        cfg.titleLineBreakMode = .byTruncatingTail
        return cfg
    }

    private func setReturnBarTimer(active: Bool) {
        if active {
            guard timer == nil else { return }
            timer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in
                MainActor.assumeIsolated { self?.renderReturnBarTitle() }
            }
        } else {
            timer?.invalidate()
            timer = nil
        }
    }

    private func render() {
        let state = env.store.state
        let nav = env.navigation
        // tabs
        if tabs.selectedIndex != nav.tab.rawValue { tabs.selectedIndex = nav.tab.rawValue }
        let missed = state.missedCalls.count
        tabs.viewControllers?[AppTab.history.rawValue].tabBarItem.badgeValue = missed > 0 ? String(missed) : nil
        if nav.tab == .history, missed > 0 { env.store.clearMissedCalls() }
        if nav.accountToEdit != nil || nav.addAccountRequested, nav.tab != .settings { nav.tab = .settings }

        // A new call (incoming, or placed elsewhere) or a new takeover prompt always brings the call screen back.
        let ids = Set(state.calls.keys.map(\.rawValue))
        if !ids.subtracting(knownCalls).isEmpty, nav.callScreenMinimized { nav.callScreenMinimized = false }
        knownCalls = ids
        let handoff = env.store.handoff.snapshot
        let ringing = Set(handoff.ringing.map(\.id))
        if !ringing.subtracting(knownHandoffs).isEmpty, nav.callScreenMinimized { nav.callScreenMinimized = false }
        knownHandoffs = ringing
        // The takeover prompt stays up from ringing through claiming and connecting (until its call is in the state).
        let takingOver = handoff.incoming.contains { $0.phase == .incoming || $0.phase == .claiming || $0.phase == .connecting }
        let wantsCallScreen = (!state.calls.isEmpty || takingOver) && !nav.callScreenMinimized
        handoffBanner.render(env)
        bannerBox.isHidden = handoffBanner.isHidden
        if wantsCallScreen {
            if let existing = inCall, existing.presentingViewController == nil && !existing.isBeingPresented {
                inCall = nil
            }
            if inCall == nil, !topPresented.isBeingPresented && !topPresented.isBeingDismissed {
                let vc = InCallViewController(env: env)
                vc.modalPresentationStyle = .fullScreen
                inCall = vc
                topPresented.present(vc, animated: true)
            }
        } else if let vc = inCall {
            inCall = nil
            vc.presentingViewController?.dismiss(animated: true)
        }
        let showBar = !state.liveCalls.isEmpty && nav.callScreenMinimized
        returnBarContainer.isHidden = !showBar
        returnBar.isHidden = !showBar
        setReturnBarTimer(active: showBar)
        renderReturnBarTitle()

        // store errors (engine failures, intent failures)
        let host = topPresented
        if !host.isBeingPresented && !host.isBeingDismissed {
            if let e = state.lastError, e.id != shownError {
                shownError = e.id
                let a = UIAlertController(title: e.title, message: e.detail, preferredStyle: .alert)
                a.addAction(UIAlertAction(title: L("OK"), style: .default) { [weak self] _ in self?.env.store.dismissError() })
                host.present(a, animated: true)
            } else if case .failed(let e) = state.engine, shownError != e.id {
                shownError = e.id
                showError(e)
            }
        }
    }

    private func renderReturnBarTitle() {
        guard !returnBar.isHidden, let call = env.displayState.focusedCall else { return }
        let card = CallCardPresentation.make(call, accountTitle: nil)
        var t = L("Return to call \u{00B7} \(card.remoteName)")
        if card.showsDuration, let d = call.duration(at: Date()) { t = L("Return to call \u{00B7} \(card.remoteName) \u{00B7} \(DurationFormat.string(d))") }
        returnBar.configuration?.attributedTitle = AttributedString(t, attributes: AttributeContainer([.font: DGFont.font(.label)]))
        returnBar.accessibilityLabel = L("Return to call with \(card.remoteName), \(card.state.text)")
    }
}

extension RootViewController: UITabBarControllerDelegate {
    func tabBarController(_ tabBarController: UITabBarController, didSelect viewController: UIViewController) {
        env.navigation.tab = AppTab(rawValue: tabBarController.selectedIndex) ?? .phone
    }
}
