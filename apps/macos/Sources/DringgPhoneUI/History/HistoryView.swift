import AppKit
import DringgAppCore
import DringgKit
import SwiftUI

/// History tab (U-06): newest first, paged on scroll, a read-through of the core's call history.
/// Double-click or Return = call back; the context menu has Call back, Copy number/address and Delete entry.
struct HistoryView: View {
    let store: AppStore
    @Bindable var model: HistoryModel
    @State private var selection: Int64?
    @State private var confirmClear = false

    var body: some View {
        VStack(spacing: 0) {
            if let reason = model.unavailableReason, !store.persistence.isEnabled, store.engineStatus == .running {
                placeholder(symbol: "clock.badge.exclamationmark", title: L("History is not recorded"), text: reason)
            } else {
                header
                if let error = model.error { ErrorBanner(error: error) { model.dismissError() } }
                if model.entries.isEmpty && model.loaded {
                    placeholder(symbol: "clock.arrow.circlepath", title: L("No calls yet"), text: L("Calls you make and receive appear here."))
                } else {
                    list
                }
            }
        }
        .task(id: store.engineStatus) { if store.engineStatus == .running { await model.reload() } }
        .confirmationDialog(L("Clear all call history?"), isPresented: $confirmClear) {
            Button(L("Clear History"), role: .destructive) { Task { await model.clear() } }
            Button(L("Cancel"), role: .cancel) {}
        } message: {
            Text(L("All \(model.total) entries are deleted from this Mac. This cannot be undone."))
        }
    }

    private var header: some View {
        HStack {
            Text(L("History")).dgText(.title)
            Spacer(minLength: DGSpace.s2)
            Button(L("Clear history\u{2026}")) { confirmClear = true }
                .buttonStyle(.dg(.secondary)).disabled(model.entries.isEmpty)
                .accessibilityLabel(L("Clear history"))
        }
        .padding(.horizontal, DGSpace.s4).padding(.vertical, DGSpace.s2)
    }

    private var list: some View {
        let rows = model.rows
        return List(selection: $selection) {
            ForEach(rows) { row in
                HistoryRowView(row: row, callBackReason: model.entry(id: row.id).flatMap { model.callBackDisabledReason($0) }) {
                    if let e = model.entry(id: row.id) { Task { await model.callBack(e) } }
                }
                .tag(row.id)
                .task { await model.loadMoreIfNeeded(after: row.id) }
            }
        }
        .listStyle(.inset)
        .contextMenu(forSelectionType: Int64.self) { ids in
            if let id = ids.first, let e = model.entry(id: id) {
                let row = HistoryRowPresentation.make(e)
                Button(L("Call back")) { Task { await model.callBack(e) } }
                    .disabled(model.callBackDisabledReason(e) != nil)
                Button(L("Copy number/address")) { copy(row.copyText) }.disabled(row.copyText == nil)
                Divider()
                Button(L("Delete entry"), role: .destructive) { Task { await model.delete(id) } }
            }
        } primaryAction: { ids in
            if let id = ids.first, let e = model.entry(id: id) { Task { await model.callBack(e) } }
        }
        .onDeleteCommand { if let id = selection { Task { await model.delete(id) } } }
        .accessibilityLabel(L("Call history"))
    }

    private func copy(_ text: String?) {
        guard let text else { return }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    private func placeholder(symbol: String, title: String, text: String) -> some View {
        VStack(spacing: DGSpace.s2) {
            Image(systemName: symbol).symbolRenderingMode(.hierarchical).font(.system(size: 28))
                .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
            Text(title).dgText(.title)
            Text(text).dgText(.body).foregroundStyle(Color.dg.textSecondary).multilineTextAlignment(.center)
        }
        .padding(DGSpace.s4)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

struct HistoryRowView: View {
    let row: HistoryRowPresentation
    /// Why calling back is not possible right now, nil when it is.
    let callBackReason: String?
    let callBack: () -> Void

    var body: some View {
        HStack(spacing: DGSpace.s3) {
            Image(systemName: row.symbol)
                .foregroundStyle(row.isMissed ? Color.dg.stateError : Color.dg.textSecondary)
                .frame(width: 20).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(row.title).dgText(.body).lineLimit(1).truncationMode(.middle)
                    .foregroundStyle(row.isMissed ? Color.dg.stateError : Color.dg.text)
                Text(secondLine).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(1).truncationMode(.tail)
                if let note = row.note {
                    Text(note).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(1)
                }
            }
            Spacer(minLength: DGSpace.s2)
            if row.srtp {
                Image(systemName: "lock.fill").foregroundStyle(Color.dg.textSecondary).help(L("Encrypted (SRTP)"))
                    .accessibilityHidden(true)
            }
            if let d = row.durationText {
                Text(d).dgText(.body).monospacedDigit().foregroundStyle(Color.dg.textSecondary)
            }
            Button(action: callBack) { Image(systemName: "phone.fill") }
                .buttonStyle(.dg(.tertiary)).disabled(callBackReason != nil || !row.canCallBack)
                .help(callBackReason ?? L("Call back")).accessibilityLabel(L("Call back \(row.title)"))
        }
        .frame(minHeight: 44)
        .contentShape(Rectangle())
        .accessibilityElement(children: .contain)
        .accessibilityLabel(row.accessibilityLabel)
    }

    private var secondLine: String {
        var parts = [row.label]
        if let s = row.subtitle { parts.append(s) }
        if let a = row.accountLabel { parts.append(a) }
        parts.append(row.timeText)
        return parts.joined(separator: " \u{00B7} ")
    }
}
