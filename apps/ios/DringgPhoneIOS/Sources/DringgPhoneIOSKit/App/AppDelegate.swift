import DringgAppCore
import Intents
import os
import UIKit

/// UIKit entry points. The app target's `main.swift` passes `AppDelegate` to `UIApplicationMain`.
public final class AppDelegate: UIResponder, UIApplicationDelegate {
    public func application(_ application: UIApplication,
                            didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        let env = AppEnvironment.makeShared()
        env.start()
        #if targetEnvironment(simulator)
        if env.config.autopilot { Autopilot.start(env) }
        #endif
        return true
    }

    public func application(_ application: UIApplication, configurationForConnecting connectingSceneSession: UISceneSession,
                            options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        let c = UISceneConfiguration(name: "Default", sessionRole: connectingSceneSession.role)
        c.delegateClass = SceneDelegate.self
        return c
    }

    public func applicationWillTerminate(_ application: UIApplication) {
        AppEnvironment.shared?.shutdownForTermination()
    }
}

public final class SceneDelegate: UIResponder, UIWindowSceneDelegate {
    public var window: UIWindow?
    private var appearanceObservation: ObservationLoop?

    public func scene(_ scene: UIScene, willConnectTo session: UISceneSession, options connectionOptions: UIScene.ConnectionOptions) {
        guard let windowScene = scene as? UIWindowScene, let env = AppEnvironment.shared else { return }
        let window = UIWindow(windowScene: windowScene)
        window.tintColor = DGLiquidPalette.accent
        window.rootViewController = RootViewController(env: env)
        self.window = window
        // Appearance: System/Light/Dark from the shared preference, applied to the whole scene before it is shown.
        appearanceObservation = ObservationLoop { [weak self, weak env] in
            guard let env else { return }
            self?.window?.overrideUserInterfaceStyle = Self.style(env.preferences.appearance)
        }
        window.makeKeyAndVisible()
        #if targetEnvironment(simulator)
        if let scene = env.config.screenshotScene { ScreenshotScenes.run(scene, env: env, window: window) }
        #endif
        handle(urls: connectionOptions.urlContexts.map(\.url), env: env)
        if let activity = connectionOptions.userActivities.first { handle(activity, env: env) }
    }

    public func scene(_ scene: UIScene, openURLContexts URLContexts: Set<UIOpenURLContext>) {
        guard let env = AppEnvironment.shared else { return }
        handle(urls: URLContexts.map(\.url), env: env)
    }

    public func scene(_ scene: UIScene, continue userActivity: NSUserActivity) {
        guard let env = AppEnvironment.shared else { return }
        handle(userActivity, env: env)
    }

    static func style(_ mode: AppearanceMode) -> UIUserInterfaceStyle {
        switch mode { case .system: .unspecified; case .light: .light; case .dark: .dark }
    }

    /// sip:/sips:/tel: links only pre-fill the keypad.
    private func handle(urls: [URL], env: AppEnvironment) {
        guard let url = urls.first, let dest = DialLink.destination(from: url) else { return }
        env.prefill(dest)
    }

    /// A call started from the system Recents list (includesCallsInRecents) opens the app with the number pre-filled.
    private func handle(_ activity: NSUserActivity, env: AppEnvironment) {
        guard let intent = activity.interaction?.intent as? INStartCallIntent,
              let handle = intent.contacts?.first?.personHandle?.value else { return }
        let dest = DialLink.destination(fromString: handle.contains(":") ? handle : "tel:\(handle)") ?? DialInput.sanitisePaste(handle)
        if !dest.isEmpty { env.prefill(dest) }
    }
}
