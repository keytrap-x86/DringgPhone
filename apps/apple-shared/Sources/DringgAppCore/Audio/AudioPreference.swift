import DringgKit
import Foundation

/// A device as the user chose it: by name and driver, never by the core's index (indices change on every refresh).
public struct AudioDeviceKey: Codable, Hashable, Sendable {
    public var name: String
    public var driver: String
    public init(name: String, driver: String) { self.name = name; self.driver = driver }
    public init(_ d: AudioDevice) { name = d.name; driver = d.driver }
    public func matches(_ d: AudioDevice) -> Bool { d.name == name && d.driver == driver }
}

/// The saved choice. nil = "System default". A saved device that is currently absent is kept, so it is used again
/// as soon as it is plugged back in.
public struct AudioPreference: Codable, Equatable, Sendable {
    public var input: AudioDeviceKey?
    public var output: AudioDeviceKey?
    public init(input: AudioDeviceKey? = nil, output: AudioDeviceKey? = nil) { self.input = input; self.output = output }

    static func defaultsKey(_ identity: AppIdentity) -> String { identity.defaultsKey("audioDevices") }

    public static func load(from defaults: UserDefaults, identity: AppIdentity) -> AudioPreference {
        guard let data = defaults.data(forKey: defaultsKey(identity)),
              let p = try? JSONDecoder().decode(AudioPreference.self, from: data) else { return AudioPreference() }
        return p
    }

    public func save(to defaults: UserDefaults, identity: AppIdentity) {
        if let data = try? JSONEncoder().encode(self) { defaults.set(data, forKey: Self.defaultsKey(identity)) }
    }
}

/// Maps the saved preference onto the core's current device list. Pure.
public enum AudioSelectionResolver {
    public struct Plan: Equatable, Sendable {
        public var capture: AudioDeviceSelection
        public var playback: AudioDeviceSelection
        /// Saved devices that are not in the list now (the system default is used meanwhile).
        public var missingInput: AudioDeviceKey?
        public var missingOutput: AudioDeviceKey?
    }

    public static func resolve(_ p: AudioPreference, devices: [AudioDevice]) -> Plan {
        func pick(_ key: AudioDeviceKey?, _ usable: (AudioDevice) -> Bool) -> (AudioDeviceSelection, AudioDeviceKey?) {
            guard let key else { return (.systemDefault, nil) }
            if let d = devices.first(where: { usable($0) && key.matches($0) }) { return (.device(d.id), nil) }
            return (.systemDefault, key)
        }
        let i = pick(p.input) { $0.inputChannels > 0 }
        let o = pick(p.output) { $0.outputChannels > 0 }
        return Plan(capture: i.0, playback: o.0, missingInput: i.1, missingOutput: o.1)
    }

    public static func notices(_ plan: Plan) -> [String] {
        var n: [String] = []
        if let k = plan.missingInput { n.append(L("Microphone \u{201C}\(k.name)\u{201D} is not connected. The system default is used until it is back.")) }
        if let k = plan.missingOutput { n.append(L("Speaker \u{201C}\(k.name)\u{201D} is not connected. The system default is used until it is back.")) }
        return n
    }
}

/// One entry of a picker.
public struct AudioChoice: Equatable, Sendable, Identifiable {
    public let key: AudioDeviceKey?
    public let title: String
    /// False for a saved device that is not connected now (shown struck-through with a hint).
    public let connected: Bool
    public var id: String { key.map { "\($0.driver)\u{1F}\($0.name)" } ?? "default" }

    /// "System default (current name)" first, then the connected devices, then the saved-but-absent device.
    public static func choices(devices: [AudioDevice], saved: AudioDeviceKey?, input: Bool) -> [AudioChoice] {
        let usable = devices.filter { input ? $0.inputChannels > 0 : $0.outputChannels > 0 }
        let current = usable.first { input ? $0.isDefaultInput : $0.isDefaultOutput }
        var out = [AudioChoice(key: nil, title: current.map { L("System default (\($0.name))") } ?? L("System default"), connected: true)]
        for d in usable { out.append(AudioChoice(key: AudioDeviceKey(d), title: d.name, connected: true)) }
        if let saved, !usable.contains(where: { saved.matches($0) }) {
            out.append(AudioChoice(key: saved, title: L("\(saved.name) (not connected)"), connected: false))
        }
        return out
    }
}
