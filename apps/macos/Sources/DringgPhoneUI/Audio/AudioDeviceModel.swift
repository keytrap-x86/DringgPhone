import DringgKit
import Foundation
import Observation
import os

/// What the picker shows and does. Reads the core's device list, applies the saved preference (by name and driver) at
/// launch and after every refresh, reloads when the core reports `audioDevicesChanged`, and asks the core to refresh
/// when the OS reports a hardware change. No sound is handled here.
@MainActor
@Observable
public final class AudioDeviceModel {
    public private(set) var devices: [AudioDevice] = []
    public private(set) var capture: AudioDeviceSelection = .systemDefault
    public private(set) var playback: AudioDeviceSelection = .systemDefault
    public private(set) var preference: AudioPreference
    /// Saved devices that are currently absent (visible notice; the system default is in use).
    public private(set) var notices: [String] = []
    public private(set) var error: PresentableError?
    public private(set) var microphone: MicrophoneAccess

    @ObservationIgnored private let store: AppStore
    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let identity: AppIdentity
    @ObservationIgnored private let monitor: any AudioHardwareMonitor
    @ObservationIgnored private let permission: any MicrophonePermissionChecking
    @ObservationIgnored private var started = false
    @ObservationIgnored private var reloading = false
    @ObservationIgnored private var reloadAgain = false
    @ObservationIgnored private var refreshAgain = false
    @ObservationIgnored private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "audio")

    public init(store: AppStore, defaults: UserDefaults = .standard, identity: AppIdentity = .current,
                monitor: any AudioHardwareMonitor = CoreAudioHardwareMonitor(),
                permission: any MicrophonePermissionChecking = SystemMicrophonePermission()) {
        self.store = store; self.defaults = defaults; self.identity = identity
        self.monitor = monitor; self.permission = permission
        preference = AudioPreference.load(from: defaults, identity: identity)
        microphone = permission.current()
    }

    public var inputChoices: [AudioChoice] { AudioChoice.choices(devices: devices, saved: preference.input, input: true) }
    public var outputChoices: [AudioChoice] { AudioChoice.choices(devices: devices, saved: preference.output, input: false) }
    public var showsMicrophoneNotice: Bool { microphone.isBlocked }

    // MARK: lifecycle

    /// The engine exists: load devices, apply the saved choice, start listening for hardware changes.
    public func engineStarted() {
        guard !started else { return }
        started = true
        monitor.start { [weak self] in
            Task { @MainActor in await self?.reload(refreshCore: true) }
        }
        Task { await reload(refreshCore: false) }
    }

    /// Removes the CoreAudio listener. Called before the engine is shut down.
    public func willShutdown() {
        started = false
        monitor.stop()
    }

    /// Follows `AppState.audioDevicesRevision` (the core emitted `audioDevicesChanged`).
    public func stateDidChange(old: AppState, new: AppState) {
        guard started, old.audioDevicesRevision != new.audioDevicesRevision else { return }
        Task { await reload(refreshCore: false) }
    }

    public func refreshMicrophone() { microphone = permission.current() }
    public func dismissError() { error = nil }

    // MARK: reload

    /// Re-reads the device list (after asking the core to re-enumerate when `refreshCore`), re-applies the saved
    /// preference, publishes the result. Concurrent requests are coalesced.
    public func reload(refreshCore: Bool) async {
        if reloading { reloadAgain = true; refreshAgain = refreshAgain || refreshCore; return }
        reloading = true
        var refresh = refreshCore
        repeat {
            reloadAgain = false; refreshAgain = false
            await reloadOnce(refresh: refresh)
            refresh = refreshAgain
        } while reloadAgain
        reloading = false
    }

    private struct Snapshot: Sendable {
        let devices: [AudioDevice]
        let capture: AudioDeviceSelection
        let playback: AudioDeviceSelection
    }

    private func readSnapshot() async -> Result<Snapshot, PresentableError> {
        await store.performResult("Read audio devices") { c in
            let d = try c.audioDevices()
            let s = try c.selectedAudioDevices()
            return Snapshot(devices: d, capture: s.capture, playback: s.playback)
        }
    }

    private func reloadOnce(refresh: Bool) async {
        if refresh, case .failure(let e) = await store.performResult("Refresh audio devices", { try $0.refreshAudioDevices() }) {
            Self.log.error("refresh audio devices failed: \(e.detail, privacy: .public)")
        }
        guard var snap = await readSnapshot().get(orLog: Self.log) else { return }
        // The core clears a vanished selection to the system default; the saved preference decides what we want.
        let plan = AudioSelectionResolver.resolve(preference, devices: snap.devices)
        if plan.capture != snap.capture || plan.playback != snap.playback {
            let (cap, play) = (plan.capture, plan.playback)
            switch await store.performResult("Apply audio devices", { try $0.setAudioDevices(capture: cap, playback: play) }) {
            case .success:
                if case .success(let s) = await readSnapshot() { snap = s }
            case .failure(let e):
                error = e
            }
        }
        devices = snap.devices
        capture = snap.capture; playback = snap.playback
        notices = AudioSelectionResolver.notices(AudioSelectionResolver.resolve(preference, devices: snap.devices))
    }

    // MARK: user choices

    public func selectInput(_ key: AudioDeviceKey?) async { await select(AudioPreference(input: key, output: preference.output)) }
    public func selectOutput(_ key: AudioDeviceKey?) async { await select(AudioPreference(input: preference.input, output: key)) }

    /// Applies immediately (also mid-call; the core makes a brief gap) and saves only if the core accepted it.
    private func select(_ p: AudioPreference) async {
        error = nil
        let plan = AudioSelectionResolver.resolve(p, devices: devices)
        let (cap, play) = (plan.capture, plan.playback)
        switch await store.performResult("Select audio device", { try $0.setAudioDevices(capture: cap, playback: play) }) {
        case .success:
            preference = p
            p.save(to: defaults, identity: identity)
            await reload(refreshCore: false)
        case .failure(let e):
            error = e
            await reload(refreshCore: false)   // the lists may have changed under us
        }
    }
}

private extension Result where Success: Sendable, Failure == PresentableError {
    @MainActor func get(orLog log: Logger) -> Success? {
        switch self {
        case .success(let v): return v
        case .failure(let e): log.error("\(e.detail, privacy: .public)"); return nil
        }
    }
}
