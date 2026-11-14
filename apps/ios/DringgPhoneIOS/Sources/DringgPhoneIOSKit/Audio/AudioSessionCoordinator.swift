import DringgAppCore
import Foundation
import Observation
import os

/// The parts of `AVAudioSession` the app uses. `SystemAudioSession` is the real one; tests use a fake.
@MainActor
public protocol AudioSessionControlling: AnyObject {
    /// `.playAndRecord`, mode `.voiceChat`, Bluetooth HFP allowed, not defaulting to the speaker. Does NOT activate.
    func configureForVoiceCall() throws
    func setActive(_ active: Bool) throws
    /// true = loudspeaker, false = the route the system picks (receiver, headset, Bluetooth).
    func overrideOutputToSpeaker(_ speaker: Bool) throws
    var currentRoute: AudioRouteSnapshot { get }
}

/// What the call screen needs to know about the route.
public struct AudioRouteSnapshot: Sendable, Equatable {
    public var speakerActive: Bool
    /// A headset, Bluetooth or other external output is available: the system route picker is the right control.
    public var hasExternalRoutes: Bool
    public init(speakerActive: Bool = false, hasExternalRoutes: Bool = false) {
        self.speakerActive = speakerActive; self.hasExternalRoutes = hasExternalRoutes
    }
}

/// Why the route changed (subset of `AVAudioSession.RouteChangeReason`).
public enum AudioRouteChange: Sendable, Equatable { case newDevice, oldDeviceUnavailable, categoryChange, override, other }

/// The engine's audio-session switch (`Engine.setAudioSessionActive`). Never called in the engine's AUTOMATIC mode.
public protocol AudioSessionSwitch: Sendable {
    func setAudioSessionActive(_ active: Bool) async
}

/// Owns the audio-session side of calls (mobile-lifecycle.md 1.1):
/// - `prepareForCall` sets category/mode before CallKit activates the session (never activates it);
/// - CallKit `didActivate`/`didDeactivate` -> `Engine.setAudioSessionActive(true/false)`, in order;
/// - interruption began -> the engine is told the session is inactive (CallKit usually also deactivates); ended with
///   `shouldResume` while CallKit still considers the session ours -> reactivate it and tell the engine;
/// - route change: nothing (the core's single iOS device follows the route), except a category change while active, which
///   leaves the audio unit silent -> restart (`false` then `true`);
/// - media services reset: the old audio unit is dead -> reconfigure and restart.
/// `session == nil` (null audio: simulator, tests) never touches AVAudioSession; the engine switch is still driven (a no-op in
/// the core with null audio), so the CallKit contract is exercised the same way.
@MainActor
@Observable
public final class AudioSessionCoordinator: CallAudioHandling {
    public private(set) var route = AudioRouteSnapshot()
    /// CallKit activated the session and has not deactivated it.
    public private(set) var callKitActive = false
    /// What the engine was last told.
    public private(set) var engineActive = false

    @ObservationIgnored private let session: (any AudioSessionControlling)?
    @ObservationIgnored private let engine: any AudioSessionSwitch
    @ObservationIgnored private let hasLiveCalls: @MainActor () -> Bool
    @ObservationIgnored private var interrupted = false
    @ObservationIgnored private var last: Task<Void, Never>?
    @ObservationIgnored private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "audio")
    @ObservationIgnored public var onTrace: ((String) -> Void)?

    public init(session: (any AudioSessionControlling)?, engine: any AudioSessionSwitch, hasLiveCalls: @escaping @MainActor () -> Bool) {
        self.session = session; self.engine = engine; self.hasLiveCalls = hasLiveCalls
        route = session?.currentRoute ?? AudioRouteSnapshot()
    }

    /// The speaker/route control works (real audio session).
    public var routeControlAvailable: Bool { session != nil }

    // MARK: CallAudioHandling

    public func prepareForCall() {
        guard let session else { return }
        do { try session.configureForVoiceCall() } catch {
            Self.log.error("audio session configuration failed: \(error.localizedDescription, privacy: .public)")
        }
    }

    public func callKitDidActivate() {
        callKitActive = true
        interrupted = false
        setEngine(true)
        refreshRoute()
    }

    public func callKitDidDeactivate() {
        callKitActive = false
        setEngine(false)
        refreshRoute()
    }

    public func providerDidReset() {
        callKitActive = false
        interrupted = false
        setEngine(false)
    }

    // MARK: system notifications

    public func interruptionBegan() {
        interrupted = true
        trace("interruption began")
        if engineActive { setEngine(false) }
    }

    public func interruptionEnded(shouldResume: Bool) {
        guard interrupted else { return }
        interrupted = false
        trace("interruption ended resume=\(shouldResume)")
        // CallKit deactivated the session meanwhile: it sends didActivate again when it gives it back.
        guard callKitActive, shouldResume, hasLiveCalls() else { return }
        do { try session?.setActive(true) } catch {
            Self.log.error("reactivating the audio session failed: \(error.localizedDescription, privacy: .public)")
            return
        }
        setEngine(true)
    }

    public func routeChanged(_ reason: AudioRouteChange) {
        refreshRoute()
        guard reason == .categoryChange, engineActive else { return }
        trace("route category change: restarting audio")
        setEngine(false)
        setEngine(true)
    }

    public func mediaServicesWereReset() {
        trace("media services reset")
        prepareForCall()
        guard callKitActive || engineActive else { return }
        setEngine(false)
        setEngine(true)
    }

    // MARK: speaker

    public func setSpeaker(_ on: Bool) throws {
        guard let session else { return }
        try session.overrideOutputToSpeaker(on)
        refreshRoute()
    }

    public func refreshRoute() { route = session?.currentRoute ?? AudioRouteSnapshot() }

    // MARK: engine switch, strictly in order

    private func setEngine(_ active: Bool) {
        engineActive = active
        trace("engine session active=\(active)")
        let previous = last
        let engine = self.engine
        last = Task {
            await previous?.value
            await engine.setAudioSessionActive(active)
        }
    }

    /// The engine was (re)created after CallKit activated the session (PUSH-002: a push call answered before the engine
    /// existed): tell the new engine what CallKit already decided. Idempotent in the core.
    public func resyncEngine() {
        guard engineActive else { return }
        trace("engine created while the session is active: re-sending active=true")
        setEngine(true)
    }

    /// Waits for the engine calls made so far (tests).
    public func settle() async { await last?.value }

    private func trace(_ s: String) {
        Self.log.info("\(s, privacy: .public)")
        onTrace?(s)
    }
}

/// The engine switch through the iOS engine client (off the main actor; the call blocks briefly on the core thread).
public struct EngineAudioSessionSwitch: AudioSessionSwitch {
    let box: EngineClientBox
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "audio")
    public init(box: EngineClientBox) { self.box = box }
    public func setAudioSessionActive(_ active: Bool) async {
        guard let client = box.client else { return }
        await Task.detached(priority: .userInitiated) {
            do { try client.setAudioSessionActive(active) } catch {
                Self.log.error("setAudioSessionActive(\(active, privacy: .public)) failed: \(String(describing: error), privacy: .public)")
            }
        }.value
    }
}
