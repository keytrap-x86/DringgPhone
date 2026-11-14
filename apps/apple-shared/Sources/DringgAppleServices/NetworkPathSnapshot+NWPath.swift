import DringgAppCore
import Foundation
import Network

extension NetworkPathSnapshot {
    public init(_ path: NWPath) {
        let first = path.availableInterfaces.first
        self.init(satisfied: path.status == .satisfied,
                  primary: first.map { InterfaceKind($0.type) },
                  interfaceNames: Set(path.availableInterfaces.map(\.name)),
                  supportsIPv4: path.supportsIPv4, supportsIPv6: path.supportsIPv6)
    }
}

extension InterfaceKind {
    public init(_ type: NWInterface.InterfaceType) {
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
