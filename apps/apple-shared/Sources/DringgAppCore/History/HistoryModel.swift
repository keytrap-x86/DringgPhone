import DringgKit
import Foundation
import Observation
import os

/// The History tab's state: a read-through of the core's call history. Only the pages that were loaded are held
/// (newest first, `pageSize` per page); nothing is mirrored into `AppState`. The list is re-read when the core emits
/// `Event.historyChanged` (`stateDidChange`), so a call that ends, a delete or the retention limit show up by themselves.
@MainActor
@Observable
public final class HistoryModel {
    public static let pageSize = 50

    /// Loaded entries, newest first.
    public private(set) var entries: [HistoryEntry] = []
    /// Rows in the core's history (what could be loaded in total).
    public private(set) var total = 0
    /// The first read finished (successfully or not).
    public private(set) var loaded = false
    public private(set) var error: PresentableError?
    /// A call-back is being placed.
    public private(set) var callingBack = false
    /// Set when no database is open: the History tab explains that calls are not recorded.
    public var unavailableReason: String? {
        switch store.persistence {
        case .enabled: nil
        case .unknown: L("The phone engine has not started yet.")
        case .disabled: L("Call history is not recorded because no database is configured.")
        case .unavailable(let path, let reason): L("Call history is off because the database could not be opened (\(path)): \(reason)")
        }
    }
    public var canLoadMore: Bool { entries.count < total }
    /// Called after a call-back was placed (the app switches to the Calls tab).
    @ObservationIgnored public var onCallPlaced: (@MainActor () -> Void)?

    @ObservationIgnored private let store: AppStore
    @ObservationIgnored private let calendar: Calendar
    @ObservationIgnored private let locale: Locale
    @ObservationIgnored private var reloading = false
    @ObservationIgnored private var reloadAgain = false
    @ObservationIgnored private var loadingMore = false
    /// Bumped by every completed reload; a page read started before it is stale and dropped.
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "history")

    public init(store: AppStore, calendar: Calendar = .current, locale: Locale = .current) {
        self.store = store; self.calendar = calendar; self.locale = locale
    }

    public var rows: [HistoryRowPresentation] {
        entries.map { HistoryRowPresentation.make($0, calendar: calendar, locale: locale) }
    }
    public func entry(id: Int64) -> HistoryEntry? { entries.first { $0.id == id } }
    public func dismissError() { error = nil }

    // MARK: reading

    /// Follows `AppState.historyRevision` (the core emitted `historyChanged`).
    public func stateDidChange(old: AppState, new: AppState) {
        guard old.historyRevision != new.historyRevision else { return }
        Task { await reload() }
    }

    /// Re-reads the pages currently shown (at least the first page) and the total. Concurrent requests are coalesced.
    public func reload() async {
        if reloading { reloadAgain = true; return }
        reloading = true
        repeat {
            reloadAgain = false
            await reloadOnce()
        } while reloadAgain
        reloading = false
    }

    private func reloadOnce() async {
        guard store.persistence.isEnabled else {
            entries = []; total = 0; loaded = true
            return
        }
        let limit = max(entries.count, Self.pageSize)
        switch await store.performResult("Load call history", { c in (try c.history(offset: 0, limit: limit), try c.historyCount()) }) {
        case .success(let (page, count)):
            entries = page; total = count; loaded = true; error = nil
            generation += 1
        case .failure(let e):
            loaded = true
            error = e
            Self.log.error("history read failed: \(e.detail, privacy: .public)")
        }
    }

    /// Paging on scroll: call when the row with `id` appears; loads the next page when it is (near) the last loaded row.
    public func loadMoreIfNeeded(after id: Int64) async {
        guard canLoadMore, entries.suffix(5).contains(where: { $0.id == id }) else { return }
        await loadMore()
    }

    public func loadMore() async {
        guard canLoadMore, !loadingMore, !reloading, store.persistence.isEnabled else { return }
        loadingMore = true
        defer { loadingMore = false }
        let offset = entries.count, started = generation, size = Self.pageSize
        switch await store.performResult("Load call history", { try $0.history(offset: offset, limit: size) }) {
        case .success(let page):
            guard started == generation else { return }   // a reload replaced the list meanwhile
            let known = Set(entries.map(\.id))
            entries.append(contentsOf: page.filter { !known.contains($0.id) })
            if page.isEmpty { total = entries.count }   // the table shrank; nothing more to load
        case .failure(let e):
            error = e
        }
    }

    // MARK: intents

    /// Deletes one row in the core. The list is re-read (the core also emits `historyChanged`).
    public func delete(_ id: Int64) async {
        switch await store.performResult("Delete call history entry", { try $0.deleteHistoryEntry(id: id) }) {
        case .success: break
        case .failure(let e) where e.code == .notFound: break   // already gone
        case .failure(let e): error = e
        }
        await reload()
    }

    public func clear() async {
        if case .failure(let e) = await store.performResult("Clear call history", { try $0.clearHistory() }) { error = e }
        await reload()
    }

    // MARK: call back

    /// The account a call back should use: the entry's own account when it still exists (it must be registered, else the
    /// call would fail and silently using another account would surprise the user); when it was deleted or the entry has
    /// none, the default account (the first registered one, as on the Dial tab).
    public static func accountForCallBack(accountUUID: UUID?, profiles: [AccountProfile], dialable: [AccountProfile]) -> Result<AccountProfile, PresentableError> {
        if let uuid = accountUUID, let own = profiles.first(where: { $0.id == uuid }) {
            if let ok = dialable.first(where: { $0.id == own.id }) { return .success(ok) }
            return .failure(PresentableError(title: L("Call back failed"),
                                             detail: L("The account \u{201C}\(NotificationText.sanitize(own.settings.title))\u{201D} is not registered.")))
        }
        if let first = dialable.first { return .success(first) }
        return .failure(PresentableError(title: L("Call back failed"), detail: L("No account is registered.")))
    }

    /// Why a call back is not possible right now, nil when it is. Same rules as the Dial tab's Call button.
    public func callBackDisabledReason(_ e: HistoryEntry) -> String? {
        let s = store.state
        return DialInput.callDisabledReason(engine: s.engine, hasAccounts: !s.profiles.isEmpty, hasRegistered: !s.dialableProfiles.isEmpty,
                                            text: e.remoteURI, placing: callingBack, liveCalls: s.liveCalls.count)
    }

    /// Calls the entry's remote party back through the same logic as the Dial tab (`AppStore.placeCall`, which also
    /// asks for the microphone first). Errors show in `error`.
    public func callBack(_ e: HistoryEntry) async {
        if let reason = callBackDisabledReason(e) {
            error = PresentableError(title: L("Call back failed"), detail: reason)
            return
        }
        let s = store.state
        switch Self.accountForCallBack(accountUUID: e.accountUUID, profiles: s.profiles, dialable: s.dialableProfiles) {
        case .failure(let err): error = err
        case .success(let profile):
            guard let account = profile.engineID else { return }
            callingBack = true; error = nil
            defer { callingBack = false }
            switch await store.placeCall(account: account, to: DialInput.destination(from: e.remoteURI)) {
            case .success: onCallPlaced?()
            case .failure(let err): error = err
            }
        }
    }
}
