import DringgKit
import Foundation

/// One call-history row as the History tab shows it. Pure mapping from the core's `HistoryEntry` (tested).
///
/// The labels use only what the entry says. The core INFERS "missed" vs "declined" from the end status (see
/// `HistoryEntry.missed`), so an incoming call that was not answered and not missed is labelled "Not answered", never
/// "declined by you", and no detail is invented for it. Every remote-controlled string goes through `NotificationText`.
public struct HistoryRowPresentation: Equatable, Sendable, Identifiable {
    public enum Kind: Sendable, Equatable { case outgoing, incoming, missed, notAnswered }

    public let id: Int64
    public let kind: Kind
    /// "Missed", "Not answered", "Outgoing" or "Incoming".
    public let label: String
    public let symbol: String
    /// Missed incoming calls use the error colour (and the word "Missed": never colour alone).
    public let isMissed: Bool
    /// Sanitised display name, else the user part of the URI, else "Unknown caller".
    public let title: String
    /// Sanitised "user@host" when it differs from the title.
    public let subtitle: String?
    /// Sanitised "user@domain" of our account at call time.
    public let accountLabel: String?
    public let timeText: String
    /// Talk time of an answered call ("00:12").
    public let durationText: String?
    /// Only for an outgoing call that did not connect: what the core recorded, e.g. "Not connected (486 Busy Here)".
    public let note: String?
    public let srtp: Bool
    /// Sanitised "user@host" for "Copy number/address"; nil when there is nothing usable.
    public let copyText: String?
    /// The entry has an address to call.
    public let canCallBack: Bool
    public let accessibilityLabel: String

    public static func make(_ e: HistoryEntry, now: Date = Date(), calendar: Calendar = .current, locale: Locale = .current) -> HistoryRowPresentation {
        let kind: Kind
        switch (e.direction, e.answered, e.missed) {
        case (.incoming, false, true): kind = .missed
        case (.incoming, false, false): kind = .notAnswered
        case (.incoming, true, _): kind = .incoming
        default: kind = .outgoing
        }
        let label: String, symbol: String
        switch kind {
        case .missed: (label, symbol) = (L("Missed"), "phone.arrow.down.left")
        case .notAnswered: (label, symbol) = (L("Not answered"), "phone.down")
        case .incoming: (label, symbol) = (L("Incoming"), "phone.arrow.down.left")
        case .outgoing: (label, symbol) = (L("Outgoing"), "phone.arrow.up.right")
        }

        let display = NotificationText.sanitize(e.remoteDisplay)
        let title = display.isEmpty ? NotificationText.callerName(fromRemoteURI: e.remoteURI) : display
        let address = NotificationText.sanitize(RemoteParty.name(from: e.remoteURI), maxCharacters: copyLimit)
        let hasAddress = !e.remoteURI.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !address.isEmpty && address != RemoteParty.unknown
        let subtitle: String? = hasAddress && address != title ? NotificationText.sanitize(address) : nil
        let account = NotificationText.sanitize(e.accountLabel)

        var note: String?
        if kind == .outgoing, !e.answered {
            let reason = NotificationText.sanitize(e.endReason, maxCharacters: 60)
            let detail = e.endSIPStatus > 0 ? "\(e.endSIPStatus)" + (reason.isEmpty ? "" : " \(reason)") : reason
            note = detail.isEmpty ? L("Not connected") : L("Not connected (\(detail))")
        }
        let duration = e.answered ? DurationFormat.string(e.duration) : nil
        let time = timeText(e.startedAt ?? e.endedAt, now: now, calendar: calendar, locale: locale)

        var parts = [label, title]
        if let note { parts.append(note) }
        if !account.isEmpty { parts.append(L("account \(account)")) }
        parts.append(time)
        if let duration { parts.append(L("duration \(duration)")) }
        if e.srtp { parts.append(L("encrypted")) }

        return HistoryRowPresentation(
            id: e.id, kind: kind, label: label, symbol: symbol, isMissed: kind == .missed, title: title, subtitle: subtitle,
            accountLabel: account.isEmpty ? nil : account, timeText: time, durationText: duration, note: note, srtp: e.srtp,
            copyText: hasAddress ? address : nil, canCallBack: hasAddress, accessibilityLabel: parts.joined(separator: ", "))
    }

    static let copyLimit = 256

    /// "Today at 14:32", "Yesterday at 14:32", otherwise a locale-aware medium date and short time.
    ///
    /// Which day an entry belongs to is decided here from the injected `now`, `calendar` and its time zone (testable, and
    /// never the machine's clock). The localised words ("Today", "Heute") and their joiner come from the system's relative
    /// date formatter, which only knows the real current date: it is fed a stand-in date with the same wall-clock time on
    /// the real today or yesterday. If a stand-in cannot keep the wall-clock time (a daylight-saving gap) or the locale has
    /// no relative words, the day word and the time are formatted separately, or the full date is shown.
    private struct FormatterKey: Hashable {
        let localeID: String
        let calendarID: Calendar.Identifier
        let timeZoneID: String
        let dateStyle: UInt
        let timeStyle: UInt
        let relative: Bool
    }

    private final class FormatterCache: @unchecked Sendable {
        private let lock = NSLock()
        private var cache: [FormatterKey: DateFormatter] = [:]

        func format(_ date: Date, dateStyle: DateFormatter.Style, timeStyle: DateFormatter.Style,
                    relative: Bool, calendar: Calendar, locale: Locale) -> String {
            let key = FormatterKey(localeID: locale.identifier, calendarID: calendar.identifier,
                                   timeZoneID: calendar.timeZone.identifier, dateStyle: dateStyle.rawValue,
                                   timeStyle: timeStyle.rawValue, relative: relative)
            lock.lock()
            defer { lock.unlock() }
            if let f = cache[key] { return f.string(from: date) }
            if cache.count >= 64 { cache.removeAll(keepingCapacity: true) }
            let f = DateFormatter()
            f.locale = locale; f.calendar = calendar; f.timeZone = calendar.timeZone
            f.dateStyle = dateStyle; f.timeStyle = timeStyle; f.doesRelativeDateFormatting = relative
            cache[key] = f
            return f.string(from: date)
        }
    }

    private static let formatterCache = FormatterCache()

    static func timeText(_ date: Date?, now: Date, calendar: Calendar, locale: Locale) -> String {
        guard let date else { return L("Unknown time") }
        func format(_ d: Date, _ dateStyle: DateFormatter.Style, _ timeStyle: DateFormatter.Style, relative: Bool) -> String {
            formatterCache.format(d, dateStyle: dateStyle, timeStyle: timeStyle, relative: relative, calendar: calendar, locale: locale)
        }
        let absolute = format(date, .medium, .short, relative: false)
        let delta: Int
        if calendar.isDate(date, inSameDayAs: now) { delta = 0 }
        else if let y = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(date, inSameDayAs: y) { delta = -1 }
        else { return absolute }

        let wall = calendar.dateComponents([.hour, .minute, .second], from: date)
        guard let realStart = calendar.date(byAdding: .day, value: delta, to: calendar.startOfDay(for: Date())) else { return absolute }
        func standIn(hour: Int, minute: Int, second: Int) -> Date? {
            calendar.date(bySettingHour: hour, minute: minute, second: second, of: realStart, matchingPolicy: .nextTime)
        }
        // Whether the system produced a relative word (it prints the plain date when the locale has none).
        func relativeWord(_ at: Date) -> String? {
            let rel = format(at, .medium, .none, relative: true)
            return rel == format(at, .medium, .none, relative: false) ? nil : rel
        }
        if let p = standIn(hour: wall.hour ?? 0, minute: wall.minute ?? 0, second: wall.second ?? 0),
           calendar.dateComponents([.hour, .minute], from: p) == DateComponents(hour: wall.hour, minute: wall.minute),
           relativeWord(p) != nil {
            return format(p, .medium, .short, relative: true)
        }
        if let noon = standIn(hour: 12, minute: 0, second: 0), let word = relativeWord(noon) {
            return L("\(word), \(format(date, .none, .short, relative: false))")
        }
        return absolute
    }
}
