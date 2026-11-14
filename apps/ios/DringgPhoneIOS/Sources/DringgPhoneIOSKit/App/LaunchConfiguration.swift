import Foundation

/// Process switches read once at launch. Development and test switches only; nothing here is a user setting.
///
/// - `DRINGG_NULL_AUDIO=1` (environment) or `-DringgNullAudio YES` (argument): the engine uses the null audio device and the app
///   never touches `AVAudioSession` or asks for the microphone. In the SIMULATOR this is always on (the simulator's audio is the
///   Mac's real microphone, and using it would raise a macOS permission prompt); the switch is still passed in every scripted run.
/// - `DRINGG_AUTOPILOT=1` / `-DringgAutopilot YES`: runs the end-to-end script (`Autopilot`), simulator builds only. It reads
///   `DRINGG_AUTOPILOT_SERVER` (host, default 127.0.0.1) and `DRINGG_AUTOPILOT_PASSWORD` (never logged).
/// - `DRINGG_CALLKIT=loopback`: simulator only. The simulator's CallKit disconnects every call at once (no call UI host), so
///   scripted runs can use `LoopbackCallKit` instead of `CXProvider`/`CXCallController`; default is the system CallKit.
/// - `DRINGG_SCREENSHOT_SCENE=<name>`: shows a fixed screen for the screenshot script (`ScreenshotScenes`), simulator only.
public struct LaunchConfiguration: Sendable, Equatable {
    public var nullAudio: Bool
    public var autopilot: Bool
    public var autopilotServer: String
    /// Not part of `description`; never logged.
    public var autopilotPassword: String?
    public var screenshotScene: String?
    public var loopbackCallKit = false

    public static let isSimulator: Bool = {
        #if targetEnvironment(simulator)
        true
        #else
        false
        #endif
    }()

    public init(nullAudio: Bool = false, autopilot: Bool = false, autopilotServer: String = "127.0.0.1",
                autopilotPassword: String? = nil, screenshotScene: String? = nil) {
        self.nullAudio = nullAudio; self.autopilot = autopilot; self.autopilotServer = autopilotServer
        self.autopilotPassword = autopilotPassword; self.screenshotScene = screenshotScene
    }

    /// Parses the environment and arguments. `simulator` forces null audio and is the only place autopilot and scenes run.
    public static func parse(environment: [String: String], arguments: [String], simulator: Bool) -> LaunchConfiguration {
        func flag(_ env: String, _ arg: String) -> Bool {
            if let v = environment[env], ["1", "yes", "true"].contains(v.lowercased()) { return true }
            if let i = arguments.firstIndex(of: arg) {
                let next = arguments.index(after: i) < arguments.endIndex ? arguments[arguments.index(after: i)].lowercased() : "yes"
                return ["1", "yes", "true"].contains(next) || next.hasPrefix("-")
            }
            return false
        }
        var c = LaunchConfiguration()
        c.nullAudio = simulator || flag("DRINGG_NULL_AUDIO", "-DringgNullAudio")
        c.autopilot = simulator && flag("DRINGG_AUTOPILOT", "-DringgAutopilot")
        if let s = environment["DRINGG_AUTOPILOT_SERVER"], !s.isEmpty { c.autopilotServer = s }
        c.autopilotPassword = environment["DRINGG_AUTOPILOT_PASSWORD"].flatMap { $0.isEmpty ? nil : $0 }
        c.loopbackCallKit = simulator && environment["DRINGG_CALLKIT"]?.lowercased() == "loopback"
        c.screenshotScene = simulator ? environment["DRINGG_SCREENSHOT_SCENE"].flatMap { $0.isEmpty ? nil : $0 } : nil
        return c
    }

    public static let current = parse(environment: ProcessInfo.processInfo.environment,
                                      arguments: ProcessInfo.processInfo.arguments, simulator: isSimulator)
}
