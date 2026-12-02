import Foundation

/// The per-account settings of "Move to device" (park template and slot range) and of the call pickup (the code), kept in
/// the app's defaults: `<bundle id>.pref.park.template.<uuid>`, `park.slots.<uuid>` and `pickup.code.<uuid>`, removed when
/// empty and when the account is deleted. Provider configuration only: neither a secret nor personal data. Reads never fail.
public struct HandoffPrefs: @unchecked Sendable {   // UserDefaults is thread-safe
    private let defaults: UserDefaults
    private let identity: AppIdentity

    public init(defaults: UserDefaults = .standard, identity: AppIdentity = .current) {
        self.defaults = defaults; self.identity = identity
    }

    private func templateKey(_ id: UUID) -> String { identity.defaultsKey("park.template.\(id.uuidString)") }
    private func slotsKey(_ id: UUID) -> String { identity.defaultsKey("park.slots.\(id.uuidString)") }
    private func pickupKey(_ id: UUID) -> String { identity.defaultsKey("pickup.code.\(id.uuidString)") }

    public func park(_ id: UUID) -> ParkSettings {
        ParkSettings(template: defaults.string(forKey: templateKey(id)) ?? "", slots: defaults.string(forKey: slotsKey(id)) ?? "")
    }

    /// Saves valid settings trimmed (both empty turns the feature off); returns the problem when nothing was saved.
    @discardableResult
    public func setPark(_ id: UUID, _ settings: ParkSettings) -> ParkProblem {
        switch settings.check().problem {
        case .notConfigured:
            defaults.removeObject(forKey: templateKey(id)); defaults.removeObject(forKey: slotsKey(id))
        case .ok:
            defaults.set(settings.template.trimmingCharacters(in: .whitespaces), forKey: templateKey(id))
            defaults.set(settings.slots.trimmingCharacters(in: .whitespaces), forKey: slotsKey(id))
        case let problem:
            return problem
        }
        return .ok
    }

    public func pickupCode(_ id: UUID) -> String { defaults.string(forKey: pickupKey(id)) ?? "" }

    /// Saves a valid code (empty turns the feature off); returns the problem when nothing was saved.
    @discardableResult
    public func setPickupCode(_ id: UUID, _ code: String) -> PickupProblem {
        let (kept, problem) = Pickup.checkCode(code)
        switch problem {
        case .notConfigured: defaults.removeObject(forKey: pickupKey(id))
        case .ok: defaults.set(kept, forKey: pickupKey(id))
        case .invalid: return problem
        }
        return .ok
    }

    /// The account was deleted.
    public func clear(_ id: UUID) {
        defaults.removeObject(forKey: templateKey(id))
        defaults.removeObject(forKey: slotsKey(id))
        defaults.removeObject(forKey: pickupKey(id))
    }
}
