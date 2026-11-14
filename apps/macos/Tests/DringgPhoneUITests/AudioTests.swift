import DringgKit
import XCTest
@testable import DringgPhoneUI

final class FakeHardwareMonitor: AudioHardwareMonitor, @unchecked Sendable {
    private let lock = NSLock()
    private var _cb: (@Sendable () -> Void)?
    private var _starts = 0, _stops = 0
    var starts: Int { lock.lock(); defer { lock.unlock() }; return _starts }
    var stops: Int { lock.lock(); defer { lock.unlock() }; return _stops }
    func start(_ onChange: @escaping @Sendable () -> Void) { lock.lock(); _cb = onChange; _starts += 1; lock.unlock() }
    func stop() { lock.lock(); _cb = nil; _stops += 1; lock.unlock() }
    func fire() { lock.lock(); let c = _cb; lock.unlock(); c?() }
}

struct FakeMic: MicrophonePermissionChecking {
    var value: MicrophoneAccess
    func current() -> MicrophoneAccess { value }
    func requestAccess() async -> Bool { value == .authorized }
}

func dev(_ id: Int32, _ name: String, driver: String = "CoreAudio", inCh: Int32 = 1, outCh: Int32 = 1, defIn: Bool = false, defOut: Bool = false) -> AudioDevice {
    AudioDevice(id: id, name: name, driver: driver, inputChannels: inCh, outputChannels: outCh, isDefaultInput: defIn, isDefaultOutput: defOut)
}

final class AudioResolverTests: XCTestCase {
    let mic = dev(0, "MacBook Microphone", outCh: 0, defIn: true)
    let spk = dev(1, "MacBook Speakers", inCh: 0, defOut: true)
    let headset = dev(2, "USB Headset")

    func testResolveByNameAndDriverNotIndex() {
        let p = AudioPreference(input: AudioDeviceKey(headset), output: AudioDeviceKey(headset))
        var plan = AudioSelectionResolver.resolve(p, devices: [mic, spk, headset])
        XCTAssertEqual(plan.capture, .device(2)); XCTAssertEqual(plan.playback, .device(2))
        // after a re-plug the index changed
        plan = AudioSelectionResolver.resolve(p, devices: [mic, headset.with(id: 0), spk.with(id: 1)])
        XCTAssertEqual(plan.capture, .device(0))
        XCTAssertNil(plan.missingInput)
        // same name, other driver is a different device
        plan = AudioSelectionResolver.resolve(p, devices: [dev(0, "USB Headset", driver: "Other")])
        XCTAssertEqual(plan.capture, .systemDefault); XCTAssertEqual(plan.missingInput, AudioDeviceKey(headset))
    }

    func testMissingDeviceFallsBackToDefaultWithNoticeAndKeepsPreference() {
        let p = AudioPreference(input: AudioDeviceKey(headset), output: nil)
        let plan = AudioSelectionResolver.resolve(p, devices: [mic, spk])
        XCTAssertEqual(plan.capture, .systemDefault); XCTAssertEqual(plan.playback, .systemDefault)
        XCTAssertEqual(AudioSelectionResolver.notices(plan).count, 1)
        XCTAssertTrue(AudioSelectionResolver.notices(plan)[0].contains("USB Headset"))
        XCTAssertEqual(p.input, AudioDeviceKey(headset), "preference is untouched")
    }

    func testDirectionIsRespected() {
        // an output-only device cannot be the saved microphone
        let p = AudioPreference(input: AudioDeviceKey(spk), output: AudioDeviceKey(mic))
        let plan = AudioSelectionResolver.resolve(p, devices: [mic, spk])
        XCTAssertEqual(plan.capture, .systemDefault); XCTAssertEqual(plan.playback, .systemDefault)
    }

    func testChoicesListDefaultFirstAndStrikesMissing() {
        let c = AudioChoice.choices(devices: [mic, spk, headset], saved: nil, input: true)
        XCTAssertEqual(c.map(\.title), ["System default (MacBook Microphone)", "MacBook Microphone", "USB Headset"])
        XCTAssertNil(c[0].key)
        let o = AudioChoice.choices(devices: [mic, spk], saved: AudioDeviceKey(headset), input: false)
        XCTAssertEqual(o.map(\.title), ["System default (MacBook Speakers)", "MacBook Speakers", "USB Headset (not connected)"])
        XCTAssertFalse(o.last!.connected)
        XCTAssertEqual(Set(o.map(\.id)).count, o.count)
    }

    func testPreferencePersistenceUsesBundleDerivedKey() {
        let suite = "org.dringg.phone.tests.AudioTests-71"
        UserDefaults.standard.removePersistentDomain(forName: suite)   // fixed name: no new plist per run
        let d = UserDefaults(suiteName: suite)!
        defer { d.removePersistentDomain(forName: suite) }
        let id = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")
        XCTAssertEqual(AudioPreference.load(from: d, identity: id), AudioPreference())
        let p = AudioPreference(input: AudioDeviceKey(name: "A", driver: "CoreAudio"), output: nil)
        p.save(to: d, identity: id)
        XCTAssertEqual(AudioPreference.load(from: d, identity: id), p)
        XCTAssertNotNil(d.data(forKey: "org.dringg.phone.dev.pref.audioDevices"))
        XCTAssertEqual(AudioPreference.load(from: d, identity: AppIdentity(bundleIdentifier: "org.dringg.phone")), AudioPreference(), "other copy unaffected")
    }

    func testMicrophoneAccessRules() {
        XCTAssertTrue(MicrophoneAccess.denied.isBlocked); XCTAssertTrue(MicrophoneAccess.restricted.isBlocked)
        XCTAssertFalse(MicrophoneAccess.authorized.isBlocked); XCTAssertFalse(MicrophoneAccess.notDetermined.isBlocked)
        XCTAssertEqual(MicrophoneAccess.denied.headline, "Microphone access is off \u{2014} the other party cannot hear you")
        XCTAssertTrue(MicrophoneAccess.settingsURL.absoluteString.hasSuffix("Privacy_Microphone"))
        XCTAssertNotNil(MicrophoneAccess.restricted.detail)
    }
}

extension AudioDevice {
    func with(id: Int32) -> AudioDevice {
        AudioDevice(id: id, name: name, driver: driver, inputChannels: inputChannels, outputChannels: outputChannels,
                    isDefaultInput: isDefaultInput, isDefaultOutput: isDefaultOutput)
    }
}

@MainActor
final class AudioModelTests: XCTestCase {
    var suite = ""
    var defaults: UserDefaults!
    let identity = AppIdentity(bundleIdentifier: "org.dringg.phone.test")
    let mic = dev(0, "MacBook Microphone", outCh: 0, defIn: true)
    let spk = dev(1, "MacBook Speakers", inCh: 0, defOut: true)
    let headset = dev(2, "USB Headset")

    override func setUp() async throws {
        suite = "org.dringg.phone.tests.AudioTests-109"
        UserDefaults.standard.removePersistentDomain(forName: suite)   // fixed name: no new plist per run
        defaults = UserDefaults(suiteName: suite)
    }
    override func tearDown() async throws { defaults.removePersistentDomain(forName: suite) }

    func waitUntil(_ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(5)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 10_000_000) }
        return cond()
    }

    func make(devices: [AudioDevice], pref: AudioPreference? = nil, micAccess: MicrophoneAccess = .authorized)
        async -> (AppStore, FakeEngine, FakeHardwareMonitor, AudioDeviceModel) {
        let fake = FakeEngine(); fake.devices = devices
        let store = AppStore(factory: { fake })
        if let pref { pref.save(to: defaults, identity: identity) }
        let monitor = FakeHardwareMonitor()
        let model = AudioDeviceModel(store: store, defaults: defaults, identity: identity, monitor: monitor, permission: FakeMic(value: micAccess))
        store.onEngineStarted = { model.engineStarted() }
        store.onWillShutdown = { model.willShutdown() }
        store.onStateChange = { old, new in model.stateDidChange(old: old, new: new) }
        await store.start()
        return (store, fake, monitor, model)
    }

    func testLaunchAppliesSavedPreferenceAndStartsMonitor() async {
        let (store, fake, monitor, model) = await make(devices: [mic, spk, headset], pref: AudioPreference(input: AudioDeviceKey(headset), output: AudioDeviceKey(headset)))
        let w1 = await waitUntil { model.capture == .device(2) && model.playback == .device(2) }; XCTAssertTrue(w1)
        XCTAssertEqual(fake.selected.capture, .device(2))
        XCTAssertEqual(monitor.starts, 1)
        XCTAssertEqual(model.devices.count, 3)
        XCTAssertTrue(model.notices.isEmpty)
        await store.shutdown()
        XCTAssertEqual(monitor.stops, 1, "listener removed at shutdown")
    }

    func testSavedDeviceAbsentUsesDefaultKeepsPreferenceAndComesBack() async {
        let (store, fake, monitor, model) = await make(devices: [mic, spk], pref: AudioPreference(input: AudioDeviceKey(headset), output: nil))
        let w2 = await waitUntil { !model.notices.isEmpty }; XCTAssertTrue(w2)
        XCTAssertEqual(model.capture, .systemDefault)
        XCTAssertEqual(model.preference.input, AudioDeviceKey(headset))
        XCTAssertEqual(model.inputChoices.last?.title, "USB Headset (not connected)")
        // re-plugged (hardware change -> refresh)
        fake.devicesAfterRefresh = [mic, spk, headset]
        monitor.fire()
        let w3 = await waitUntil { model.capture == .device(2) }; XCTAssertTrue(w3)
        XCTAssertTrue(model.notices.isEmpty)
        XCTAssertTrue(fake.calls.contains("refreshDevices"))
        await store.shutdown()
    }

    func testUnplugSelectedDeviceFallsBackWithNoticeAndPreferenceIsReappliedAfterRefresh() async {
        let (store, fake, monitor, model) = await make(devices: [mic, spk, headset], pref: AudioPreference(input: AudioDeviceKey(headset), output: nil))
        let w4 = await waitUntil { model.capture == .device(2) }; XCTAssertTrue(w4)
        fake.devicesAfterRefresh = [mic, spk]    // the core also clears the vanished selection itself
        monitor.fire()
        let w5 = await waitUntil { model.devices.count == 2 && model.capture == .systemDefault }; XCTAssertTrue(w5)
        XCTAssertEqual(model.notices.count, 1)
        XCTAssertEqual(model.preference.input, AudioDeviceKey(headset), "kept for the next plug-in")
        // plugged in again; ids shifted
        fake.devicesAfterRefresh = [mic.with(id: 0), headset.with(id: 1), spk.with(id: 2)]
        monitor.fire()
        let w6 = await waitUntil { model.capture == .device(1) }; XCTAssertTrue(w6)
        await store.shutdown()
    }

    func testCoreEventReloadsList() async {
        let (store, fake, _, model) = await make(devices: [mic, spk])
        let w7 = await waitUntil { model.devices.count == 2 }; XCTAssertTrue(w7)
        fake.devices = [mic, spk, headset]
        fake.send(.audioDevicesChanged)
        let w8 = await waitUntil { model.devices.count == 3 }; XCTAssertTrue(w8)
        XCTAssertEqual(store.state.audioDevicesRevision, 1)
        await store.shutdown()
    }

    func testUserSelectionAppliesPersistsAndReflectsCoreSelection() async {
        let (store, fake, _, model) = await make(devices: [mic, spk, headset])
        let w9 = await waitUntil { model.devices.count == 3 }; XCTAssertTrue(w9)
        await model.selectOutput(AudioDeviceKey(headset))
        XCTAssertEqual(model.playback, .device(2))
        XCTAssertEqual(fake.selected.playback, .device(2))
        XCTAssertEqual(AudioPreference.load(from: defaults, identity: identity).output, AudioDeviceKey(headset))
        await model.selectOutput(nil)
        XCTAssertEqual(model.playback, .systemDefault)
        XCTAssertNil(AudioPreference.load(from: defaults, identity: identity).output)
        await store.shutdown()
    }

    func testFailedSelectionIsNotPersistedAndShowsError() async {
        let (store, fake, _, model) = await make(devices: [mic, spk, headset])
        let w10 = await waitUntil { model.devices.count == 3 }; XCTAssertTrue(w10)
        fake.failWith = DringgError(rawStatus: 3, code: .notFound, message: "no such device")
        await model.selectInput(AudioDeviceKey(headset))
        fake.failWith = nil
        XCTAssertNotNil(model.error)
        XCTAssertNil(model.preference.input)
        XCTAssertNil(AudioPreference.load(from: defaults, identity: identity).input)
        await store.shutdown()
    }

    func testMicrophoneNoticeOnlyWhenBlocked() async {
        let (s1, _, _, denied) = await make(devices: [], micAccess: .denied)
        XCTAssertTrue(denied.showsMicrophoneNotice)
        await s1.shutdown()
        let (s2, _, _, ok) = await make(devices: [], micAccess: .notDetermined)
        XCTAssertFalse(ok.showsMicrophoneNotice, "undetermined: macOS asks on first use, the app does not")
        await s2.shutdown()
    }
}

final class CoreAudioMonitorTests: XCTestCase {
    func testDebouncesBurstIntoOneCallbackOffMainThread() async throws {
        let m = CoreAudioHardwareMonitor(debounce: 0.1)
        let count = Counter()
        m.start { count.hit(main: Thread.isMainThread) }
        XCTAssertTrue(m.isListeningForTesting, "real CoreAudio listeners are installed")
        for _ in 0..<5 { m.simulateNotificationForTesting() }
        try await Task.sleep(nanoseconds: 500_000_000)
        XCTAssertEqual(count.total, 1)
        XCTAssertFalse(count.onMain)
        m.stop()
        XCTAssertFalse(m.isListeningForTesting)
        m.simulateNotificationForTesting()
        try await Task.sleep(nanoseconds: 300_000_000)
        XCTAssertEqual(count.total, 1, "nothing after stop")
    }
}

final class Counter: @unchecked Sendable {
    private let lock = NSLock(); private var n = 0; private var main = false
    func hit(main m: Bool) { lock.lock(); n += 1; main = main || m; lock.unlock() }
    var total: Int { lock.lock(); defer { lock.unlock() }; return n }
    var onMain: Bool { lock.lock(); defer { lock.unlock() }; return main }
}
