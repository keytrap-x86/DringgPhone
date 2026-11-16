// Narrow C ABI: callbacks carry integer registry tokens, never Rust-owned pointers.
import AppKit
import CoreAudio
import Foundation
import Network
import UserNotifications

private typealias SourceCallback = @convention(c) @Sendable (UInt64, Int32, UnsafePointer<CChar>?) -> Void
private typealias ActionCallback = @convention(c) @Sendable (UInt64, Int32, Int32) -> Void
private typealias PolicyCallback = @convention(c) @Sendable (UInt64, Int32, Bool, Bool) -> Int32
private typealias AuthorizationCallback = @convention(c) @Sendable (UInt64, Int32) -> Void

private func onMain<T: Sendable>(_ body: @MainActor @Sendable () -> T) -> T {
    if Thread.isMainThread { return MainActor.assumeIsolated(body) }
    return DispatchQueue.main.sync(execute: body)
}

@MainActor
private final class Sources {
    private let monitor = NWPathMonitor()
    private let token: UInt64
    private let callback: SourceCallback
    private var wake: (any NSObjectProtocol)?
    private var active = true

    init(token: UInt64, callback: @escaping SourceCallback) {
        self.token = token
        self.callback = callback
        monitor.pathUpdateHandler = { [weak self] path in
            // Match the native app: ordered available-interface names and IPv4/IPv6 capabilities.
            let interfaces = path.availableInterfaces
            let primary: String? = interfaces.first.map { interface in
                switch interface.type {
                case .wifi: "wifi"
                case .wiredEthernet: "wired"
                case .cellular: "cellular"
                case .loopback: "loopback"
                default: "other"
                }
            }
            let snapshot = PathSnapshot(satisfied: path.status == .satisfied, primary: primary,
                                        names: interfaces.map(\.name), ipv4: path.supportsIPv4,
                                        ipv6: path.supportsIPv6)
            DispatchQueue.main.async { [weak self] in
                guard let self, self.active,
                      let data = try? JSONEncoder().encode(snapshot),
                      let json = String(data: data, encoding: .utf8) else { return }
                json.withCString { self.callback(self.token, 0, $0) }
            }
        }
        wake = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.didWakeNotification, object: nil, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.active else { return }
                self.callback(self.token, 1, nil)
            }
        }
        monitor.start(queue: DispatchQueue(label: "org.dringg.tauri.network"))
    }

    func stop() {
        active = false
        monitor.pathUpdateHandler = nil
        monitor.cancel()
        if let wake { NSWorkspace.shared.notificationCenter.removeObserver(wake) }
        wake = nil
    }
}

private struct PathSnapshot: Encodable, Sendable {
    let satisfied: Bool
    let primary: String?
    let names: [String]
    let ipv4: Bool
    let ipv6: Bool
}

private struct NotificationPayload: Decodable, Sendable {
    let identifier: String
    let title: String
    let body: String
    let category: String
    let call: Int32
    let passive: Bool
}

@MainActor
private final class Notifications: NSObject, UNUserNotificationCenterDelegate {
    private let center = UNUserNotificationCenter.current()
    private let token: UInt64
    private let action: ActionCallback
    private let policy: PolicyCallback
    private var active = true
    // IDs removed while add() is in flight must be removed again when it completes.
    private var generations: [String: UInt64] = [:]
    private var nextGeneration: UInt64 = 0
    private var pendingAdds = 0
    private var stopCompletions: [@Sendable () -> Void] = []

    init(token: UInt64, action: @escaping ActionCallback, policy: @escaping PolicyCallback,
         answerTitle: String, declineTitle: String) {
        self.token = token
        self.action = action
        self.policy = policy
        super.init()
        let answer = UNNotificationAction(identifier: "answer", title: answerTitle, options: [])
        let decline = UNNotificationAction(identifier: "decline", title: declineTitle, options: [.destructive])
        center.setNotificationCategories([
            UNNotificationCategory(identifier: "org.dringg.call.incoming", actions: [answer, decline], intentIdentifiers: []),
            UNNotificationCategory(identifier: "org.dringg.call.missed", actions: [], intentIdentifiers: [])
        ])
        center.delegate = self
    }

    func post(_ payload: NotificationPayload) {
        guard active else { return }
        let content = UNMutableNotificationContent()
        content.title = payload.title
        content.body = payload.body
        content.categoryIdentifier = payload.category
        content.userInfo = ["callID": payload.call]
        content.interruptionLevel = payload.passive ? .passive : .active
        // The native ringtone owns audible incoming-call feedback; missed calls are silent too.
        content.sound = nil
        nextGeneration &+= 1
        let generation = nextGeneration
        generations[payload.identifier] = generation
        pendingAdds += 1
        center.add(UNNotificationRequest(identifier: payload.identifier, content: content, trigger: nil)) { [self] _ in
            // Retain through completion: stop may run while add is still in flight. A weak
            // capture could let that late request reappear after the owner has been released.
            DispatchQueue.main.async { [self] in
                if !self.active || self.generations[payload.identifier] == nil {
                    self.retract([payload.identifier])
                }
                self.pendingAdds -= 1
                if !self.active && self.pendingAdds == 0 {
                    let completions = self.stopCompletions
                    self.stopCompletions.removeAll()
                    for completion in completions { completion() }
                }
            }
        }
    }

    private func retract(_ identifiers: [String]) {
        center.removeDeliveredNotifications(withIdentifiers: identifiers)
        center.removePendingNotificationRequests(withIdentifiers: identifiers)
    }

    func remove(_ identifiers: [String]) {
        for identifier in identifiers { generations.removeValue(forKey: identifier) }
        retract(identifiers)
    }

    func authorization(request: Bool, query: UInt64, callback: @escaping AuthorizationCallback) {
        center.getNotificationSettings { settings in
            if request && settings.authorizationStatus == .notDetermined {
                UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { granted, error in
                    callback(query, error == nil ? (granted ? 1 : 2) : 0)
                }
            } else {
                let status: Int32 = switch settings.authorizationStatus {
                case .authorized, .provisional, .ephemeral: 1
                case .denied: 2
                default: 0
                }
                callback(query, status)
            }
        }
    }

    func stop(completion: @escaping @Sendable () -> Void) {
        active = false
        remove(Array(generations.keys))
        if center.delegate === self { center.delegate = nil }
        if pendingAdds == 0 { completion() }
        else { stopCompletions.append(completion) }
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping @Sendable (UNNotificationPresentationOptions) -> Void) {
        let incoming = notification.request.content.categoryIdentifier == "org.dringg.call.incoming"
        DispatchQueue.main.async { [weak self] in
            guard let self, self.active else { completionHandler([]); return }
            let decision = self.policy(self.token, incoming ? 0 : 1, NSApp.isActive, NSApp.keyWindow != nil)
            completionHandler(decision == 0 ? [] : [.banner, .list])
        }
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse, withCompletionHandler completionHandler: @escaping @Sendable () -> Void) {
        let actionID = response.actionIdentifier
        let call = (response.notification.request.content.userInfo["callID"] as? NSNumber)?.int32Value
        DispatchQueue.main.async { [weak self] in
            defer { completionHandler() }
            guard let self, self.active else { return }
            switch actionID {
            case "answer": if let call { self.action(self.token, 0, call) }
            case "decline": if let call { self.action(self.token, 1, call) }
            case UNNotificationDefaultActionIdentifier: self.action(self.token, 2, call ?? 0)
            default: break
            }
        }
    }
}

@_cdecl("dringg_macos_sources_start")
func sourcesStart(_ token: UInt64, _ callback: @escaping @convention(c) @Sendable (UInt64, Int32, UnsafePointer<CChar>?) -> Void) -> UnsafeMutableRawPointer {
    let address = onMain { UInt(bitPattern: Unmanaged.passRetained(Sources(token: token, callback: callback)).toOpaque()) }
    return UnsafeMutableRawPointer(bitPattern: address)!
}

@_cdecl("dringg_macos_sources_stop")
func sourcesStop(_ pointer: UnsafeMutableRawPointer) {
    // Pass an integer across the dispatch boundary; pointer ownership remains at this ABI.
    let address = UInt(bitPattern: pointer)
    onMain {
        let source = Unmanaged<Sources>.fromOpaque(UnsafeMutableRawPointer(bitPattern: address)!).takeRetainedValue()
        source.stop()
    }
}

@_cdecl("dringg_macos_notifications_start")
func notificationsStart(_ token: UInt64,
    _ action: @escaping @convention(c) @Sendable (UInt64, Int32, Int32) -> Void,
    _ policy: @escaping @convention(c) @Sendable (UInt64, Int32, Bool, Bool) -> Int32,
    _ answer: UnsafePointer<CChar>, _ decline: UnsafePointer<CChar>) -> UnsafeMutableRawPointer? {
    let answerTitle = String(cString: answer), declineTitle = String(cString: decline)
    let address: UInt? = onMain {
        // UNUserNotificationCenter.current() raises an ObjC exception outside an app bundle.
        guard Bundle.main.bundleURL.pathExtension == "app" else { return nil }
        return UInt(bitPattern: Unmanaged.passRetained(Notifications(token: token, action: action, policy: policy,
                                                    answerTitle: answerTitle, declineTitle: declineTitle)).toOpaque())
    }
    return address.flatMap(UnsafeMutableRawPointer.init(bitPattern:))
}

@_cdecl("dringg_macos_notifications_post")
func notificationsPost(_ pointer: UnsafeMutableRawPointer, _ json: UnsafePointer<CChar>) {
    let address = UInt(bitPattern: pointer)
    guard let payload = try? JSONDecoder().decode(NotificationPayload.self, from: Data(String(cString: json).utf8)) else { return }
    onMain { Unmanaged<Notifications>.fromOpaque(UnsafeMutableRawPointer(bitPattern: address)!).takeUnretainedValue().post(payload) }
}

@_cdecl("dringg_macos_notifications_remove")
func notificationsRemove(_ pointer: UnsafeMutableRawPointer, _ json: UnsafePointer<CChar>) {
    let address = UInt(bitPattern: pointer)
    guard let identifiers = try? JSONDecoder().decode([String].self, from: Data(String(cString: json).utf8)) else { return }
    onMain { Unmanaged<Notifications>.fromOpaque(UnsafeMutableRawPointer(bitPattern: address)!).takeUnretainedValue().remove(identifiers) }
}

@_cdecl("dringg_macos_notifications_authorization")
func notificationsAuthorization(_ pointer: UnsafeMutableRawPointer, _ request: Bool, _ query: UInt64,
    _ callback: @escaping @convention(c) @Sendable (UInt64, Int32) -> Void) {
    let address = UInt(bitPattern: pointer)
    onMain { Unmanaged<Notifications>.fromOpaque(UnsafeMutableRawPointer(bitPattern: address)!).takeUnretainedValue().authorization(request: request, query: query, callback: callback) }
}

@_cdecl("dringg_macos_notifications_stop")
func notificationsStop(_ pointer: UnsafeMutableRawPointer, _ query: UInt64,
    _ callback: @escaping @convention(c) @Sendable (UInt64, Int32) -> Void) {
    let address = UInt(bitPattern: pointer)
    onMain {
        let notifications = Unmanaged<Notifications>.fromOpaque(UnsafeMutableRawPointer(bitPattern: address)!).takeRetainedValue()
        notifications.stop { callback(query, 1) }
    }
}

// Read only this fixed legacy domain and explicit preference allowlist. No Keychain values,
// SIP credentials, arbitrary UserDefaults domains, or source writes cross this ABI.
@_cdecl("dringg_macos_migration_preferences")
func migrationPreferences() -> UnsafeMutablePointer<CChar>? {
    let prefix = "org.dringg.phone.pref."
    let domain = UserDefaults.standard.persistentDomain(forName: "org.dringg.phone") ?? [:]
    var result: [String: Any] = [:]
    if let appearance = domain[prefix + "appearance"] as? String,
       ["system", "light", "dark"].contains(appearance) { result["appearance"] = appearance }
    for key in ["showMenuBarItem", "keepRunningInMenuBar"] {
        if let value = domain[prefix + key] as? NSNumber,
           CFGetTypeID(value) == CFBooleanGetTypeID() { result[key] = value.boolValue }
    }
    if let data = domain[prefix + "audioDevices"] as? Data, data.count <= 1_048_576,
       let audio = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] {
        var choices: [String: [String: String]] = [:]
        for key in ["input", "output"] {
            if let device = audio[key] as? [String: Any],
               let name = device["name"] as? String, let driver = device["driver"] as? String,
               name.utf8.count <= 4096, driver.utf8.count <= 4096 {
                choices[key] = ["name": name, "driver": driver]
            }
        }
        result["audioDevices"] = choices
    }
    var hints: [String: Bool] = [:]
    let hintPrefix = prefix + "hasPassword."
    for (key, value) in domain where key.hasPrefix(hintPrefix) {
        let suffix = String(key.dropFirst(hintPrefix.count))
        guard let uuid = UUID(uuidString: suffix), suffix == uuid.uuidString,
              let value = value as? NSNumber, CFGetTypeID(value) == CFBooleanGetTypeID() else { continue }
        hints[uuid.uuidString] = value.boolValue
    }
    if !hints.isEmpty { result["hasPassword"] = hints }
    guard let data = try? JSONSerialization.data(withJSONObject: result, options: [.sortedKeys]),
          data.count <= 1_048_576, let json = String(data: data, encoding: .utf8) else { return nil }
    return json.withCString { strdup($0) }
}

@_cdecl("dringg_macos_free_string")
func freeString(_ pointer: UnsafeMutablePointer<CChar>) { free(pointer) }

// Queue confinement protects the legacy CoreAudio callback API's state. The listener block
// captures this owner weakly; stop removes the exact block/queue pair and drains pending work.
private final class AudioSource: @unchecked Sendable {
    private static let selectors: [AudioObjectPropertySelector] = [
        kAudioHardwarePropertyDevices,
        kAudioHardwarePropertyDefaultInputDevice,
        kAudioHardwarePropertyDefaultOutputDevice,
    ]
    private let queue = DispatchQueue(label: "org.dringg.tauri.audio-hardware")
    private let queueKey = DispatchSpecificKey<UInt8>()
    private let token: UInt64
    private let callback: @convention(c) @Sendable (UInt64) -> Void
    // Accessed only on queue, including initialization and cleanup.
    private var listener: AudioObjectPropertyListenerBlock?
    private var installed: [AudioObjectPropertySelector] = []
    private var pending: DispatchWorkItem?
    private var generation: UInt64 = 0
    private var active = false

    init?(token: UInt64, callback: @escaping @convention(c) @Sendable (UInt64) -> Void) {
        self.token = token
        self.callback = callback
        queue.setSpecific(key: queueKey, value: 1)
        let success = queue.sync {
            let block: AudioObjectPropertyListenerBlock = { [weak self] _, _ in self?.changed() }
            listener = block
            for selector in Self.selectors {
                var address = Self.address(selector)
                guard AudioObjectAddPropertyListenerBlock(AudioObjectID(kAudioObjectSystemObject), &address, queue, block) == noErr else {
                    _ = removeListeners()
                    return false
                }
                installed.append(selector)
            }
            active = true
            return true
        }
        if !success { return nil }
    }

    private static func address(_ selector: AudioObjectPropertySelector) -> AudioObjectPropertyAddress {
        AudioObjectPropertyAddress(mSelector: selector, mScope: kAudioObjectPropertyScopeGlobal,
                                   mElement: kAudioObjectPropertyElementMain)
    }

    // CoreAudio invokes the installed block on queue; the generation check also makes
    // an already-enqueued canceled DispatchWorkItem inert after another burst or stop.
    private func changed() {
        guard active else { return }
        generation &+= 1
        let current = generation
        pending?.cancel()
        let item = DispatchWorkItem { [weak self] in
            guard let self, self.active, self.generation == current else { return }
            self.pending = nil
            self.callback(self.token)
        }
        pending = item
        queue.asyncAfter(deadline: .now() + .milliseconds(300), execute: item)
    }

    func stop() -> Int32 {
        if DispatchQueue.getSpecific(key: queueKey) == 1 { return removeListeners() }
        return queue.sync { removeListeners() }
    }

    #if DRINGG_BRIDGE_TESTING
    func simulateChange() { queue.async { self.changed() } }
    #endif

    private func removeListeners() -> Int32 {
        active = false
        generation &+= 1
        pending?.cancel()
        pending = nil
        var failures: Int32 = 0
        if let listener {
            for selector in installed {
                var address = Self.address(selector)
                if AudioObjectRemovePropertyListenerBlock(AudioObjectID(kAudioObjectSystemObject), &address, queue, listener) != noErr {
                    failures += 1
                }
            }
        }
        installed.removeAll()
        listener = nil
        return failures
    }
}

@_cdecl("dringg_macos_audio_start")
func audioStart(_ token: UInt64, _ callback: @escaping @convention(c) @Sendable (UInt64) -> Void) -> UnsafeMutableRawPointer? {
    guard let source = AudioSource(token: token, callback: callback) else { return nil }
    return Unmanaged.passRetained(source).toOpaque()
}

@_cdecl("dringg_macos_audio_stop")
func audioStop(_ pointer: UnsafeMutableRawPointer) -> Int32 {
    let source = Unmanaged<AudioSource>.fromOpaque(pointer).takeRetainedValue()
    return source.stop()
}

@_cdecl("dringg_macos_set_dock_badge")
func setDockBadge(_ count: UInt64) {
    DispatchQueue.main.async {
        NSApp.dockTile.badgeLabel = count == 0 ? nil : String(min(count, 99))
    }
}

#if DRINGG_BRIDGE_TESTING
@_cdecl("dringg_macos_audio_simulate_change")
func audioSimulateChange(_ pointer: UnsafeMutableRawPointer) {
    Unmanaged<AudioSource>.fromOpaque(pointer).takeUnretainedValue().simulateChange()
}
#endif
