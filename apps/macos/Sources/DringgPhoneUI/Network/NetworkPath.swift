import Foundation
import Network

/// Whether the Mac has a usable network path, as far as the system reports it. Shown by the UI ("No network connection").
public enum NetworkStatus: Sendable, Equatable {
    case online
    case offline
}

/// The kind of the preferred interface of a path.
public enum InterfaceKind: String, Sendable, Equatable {
    case wifi, wired, cellular, loopback, other
}

/// The parts of an `NWPath` the app cares about. Contains interface NAMES (en0, utun3) only to compare two snapshots;
/// they are never logged. No addresses, no SSIDs.
public struct NetworkPathSnapshot: Sendable, Equatable {
    public var satisfied: Bool
    public var primary: InterfaceKind?
    public var interfaceNames: Set<String>
    public var supportsIPv4: Bool
    public var supportsIPv6: Bool

    public init(satisfied: Bool, primary: InterfaceKind? = nil, interfaceNames: Set<String> = [],
                supportsIPv4: Bool = true, supportsIPv6: Bool = true) {
        self.satisfied = satisfied; self.primary = primary; self.interfaceNames = interfaceNames
        self.supportsIPv4 = supportsIPv4; self.supportsIPv6 = supportsIPv6
    }

    public init(_ path: NWPath) {
        let first = path.availableInterfaces.first
        self.init(satisfied: path.status == .satisfied,
                  primary: first.map { InterfaceKind($0.type) },
                  interfaceNames: Set(path.availableInterfaces.map(\.name)),
                  supportsIPv4: path.supportsIPv4, supportsIPv6: path.supportsIPv6)
    }

    public var status: NetworkStatus { satisfied ? .online : .offline }
}

extension InterfaceKind {
    init(_ type: NWInterface.InterfaceType) {
        switch type {
        case .wifi: self = .wifi
        case .wiredEthernet: self = .wired
        case .cellular: self = .cellular
        case .loopback: self = .loopback
        case .other: self = .other
        @unknown default: self = .other
        }
    }
}

/// Which path updates warrant `Engine.handleNetworkChange()`.
public enum PathChangePolicy {
    /// True when the usable path changed in a way that can leave the SIP sockets dead:
    /// - unsatisfied -> satisfied (connectivity returned);
    /// - while satisfied: another primary interface type, another set of available interface names, or a different IPv4/IPv6 support.
    /// Becoming unsatisfied does not trigger (there is nothing to re-register on; the return does), and an update that is
    /// identical in these respects (NWPathMonitor repeats updates for cost or constraint changes) does not either.
    public static func shouldTrigger(from old: NetworkPathSnapshot, to new: NetworkPathSnapshot) -> Bool {
        guard new.satisfied else { return false }
        if !old.satisfied { return true }
        return old.primary != new.primary
            || old.interfaceNames != new.interfaceNames
            || old.supportsIPv4 != new.supportsIPv4
            || old.supportsIPv6 != new.supportsIPv6
    }
}
