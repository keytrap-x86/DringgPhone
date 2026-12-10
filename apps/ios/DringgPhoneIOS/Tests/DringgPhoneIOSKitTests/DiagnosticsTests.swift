import DringgAppCore
import DringgKit
import UIKit
import XCTest
@testable import DringgPhoneIOSKit

final class DiagnosticsTests: XCTestCase {
    func testRingBufferKeepsTheLatestLinesInOrder() {
        let b = LogRingBuffer(capacity: 3)
        XCTAssertEqual(b.lines(), [])
        for i in 1...2 { b.append(.info, "m\(i)") }
        XCTAssertEqual(b.lines().map(\.message), ["m1", "m2"])
        for i in 3...7 { b.append(.debug, "m\(i)") }
        XCTAssertEqual(b.lines().map(\.message), ["m5", "m6", "m7"])
        XCTAssertEqual(b.total, 7)
        b.append(.warn, "a\nb\tc\u{1B}[0m")
        XCTAssertEqual(b.lines().last?.message, "a b c [0m", "one line per entry, no control characters")
        b.clear()
        XCTAssertEqual(b.lines(), [])
    }

    func testRingBufferIsSafeFromManyThreads() {
        let b = LogRingBuffer(capacity: 1000)
        DispatchQueue.concurrentPerform(iterations: 8) { t in for i in 0..<500 { b.append(.info, "\(t)-\(i)") } }
        XCTAssertEqual(b.total, 4000)
        XCTAssertEqual(b.lines().count, 1000)
    }

    func testTraceIsUsedForOneLaunchOnly() {
        let d = UserDefaults(suiteName: "diag-\(UUID().uuidString)")!
        let id = AppIdentity(bundleIdentifier: "org.dringg.phone.test")
        XCTAssertEqual(DiagnosticsLogLevel.levelForLaunch(d, identity: id), .info, "default")
        DiagnosticsLogLevel.store(.debug, d, identity: id)
        XCTAssertEqual(DiagnosticsLogLevel.levelForLaunch(d, identity: id), .debug)
        XCTAssertEqual(DiagnosticsLogLevel.levelForLaunch(d, identity: id), .debug, "Debug stays")
        DiagnosticsLogLevel.store(.trace, d, identity: id)
        XCTAssertEqual(DiagnosticsLogLevel.levelForLaunch(d, identity: id), .trace)
        XCTAssertEqual(DiagnosticsLogLevel.stored(d, identity: id), .info, "consumed")
        XCTAssertEqual(DiagnosticsLogLevel.levelForLaunch(d, identity: id), .info)
        d.set("bogus", forKey: id.defaultsKey("diagnosticsLogLevel"))
        XCTAssertEqual(DiagnosticsLogLevel.levelForLaunch(d, identity: id), .info)
    }

    func testNetworkSummaryHasNoAddressesOrNames() {
        let n = NetworkSummary(status: .satisfied, interfaces: [.cellular, .other], ipv4: false, ipv6: true, constrained: true, expensive: true)
        XCTAssertEqual(n.text, "Network: satisfied; interfaces: cellular, other; IPv4: no; IPv6: yes; constrained: yes; expensive: yes")
        let report = DiagnosticsReport.make(app: "0.1.0 (1)", system: "iOS 26.5, iPhone", engine: "running", logLevel: "Info",
                                            network: n, accounts: [], log: [])
        let ipv4 = try! NSRegularExpression(pattern: "\\b\\d{1,3}(\\.\\d{1,3}){3}\\b")
        XCTAssertEqual(ipv4.numberOfMatches(in: report, range: NSRange(report.startIndex..., in: report)), 0)
        XCTAssertFalse(report.contains("en0") || report.contains("pdp_ip"))
        XCTAssertTrue(report.contains("Accounts:\n  none"))
    }

    func testAccountLinesAreSanitisedAndCarryTheRegistration() {
        var s = AppState()
        let aid = AccountID(rawValue: 1)
        s.profileUpserted(AccountProfile(settings: StoredAccount(username: "1003", domain: "sip.example.com", transport: .tcp, srtp: .mandatory), engineID: aid))
        s.accountAdded(aid, config: AccountSummary(AccountConfiguration(username: "1003", domain: "sip.example.com")))
        s = reduce(s, .registration(accountID: aid, state: .failed, sipStatus: 408, reason: "Request\u{202E} Timeout\n"), now: Date())
        let lines = DiagnosticsReport.accounts(s)
        XCTAssertEqual(lines.count, 1)
        XCTAssertEqual(DiagnosticsReport.accountText(lines[0]), "1003@sip.example.com [TCP, SRTP mandatory]: failed 408 Request Timeout")
        let log = DiagnosticsReport.logText([LogLine(time: Date(timeIntervalSince1970: 0), level: .warn, message: "x")])
        XCTAssertTrue(log.hasSuffix(" WARN x"))
    }

    @MainActor
    func testVerticalScrollStackScrollsDiagnosticsLayoutAtAccessibilityExtraLarge() {
        let controller = UIViewController()
        controller.traitOverrides.preferredContentSizeCategory = .accessibilityExtraLarge
        controller.view.frame = CGRect(x: 0, y: 0, width: 320, height: 568)
        controller.view.updateTraitsIfNeeded()

        let levelControl = UISegmentedControl(items: DiagnosticsLogLevel.allCases.map(\.title))
        levelControl.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        let top = UIStackView(arrangedSubviews: [levelControl])
        top.axis = .vertical
        top.spacing = DGSpace.s2
        for text in [
            "This launch: Info. The level applies from the next launch of Dringg Phone.",
            "Network: satisfied; interfaces: wifi, cellular; IPv4: yes; IPv6: yes",
            "1003@sip.example.com [TLS, SRTP mandatory]: registered 200 OK",
            "Push: enabled; token present; last wake 2 minutes ago",
            "Kept in memory only (last 1000 lines). Passwords are never logged.",
        ] {
            let label = UILabel.dg(.caption)
            label.text = text
            top.addArrangedSubview(label)
        }
        let logView = UITextView()
        logView.isEditable = false
        logView.isScrollEnabled = true
        logView.text = "2026-12-09T00:00:00Z INFO engine started"

        let scrollStack = DGVerticalScrollStack(spacing: DGSpace.s2)
        scrollStack.stack.addArrangedSubview(top)
        scrollStack.stack.addArrangedSubview(logView)
        scrollStack.attach(to: controller.view, topInset: DGSpace.s3, bottomInset: DGSpace.s3, fillSafeAreaHeight: true)
        NSLayoutConstraint.activate([
            logView.heightAnchor.constraint(greaterThanOrEqualToConstant: 160),
            logView.heightAnchor.constraint(equalToConstant: 160).withPriority(.defaultLow),
        ])
        top.setContentCompressionResistancePriority(.required, for: .vertical)
        logView.setContentHuggingPriority(.defaultLow, for: .vertical)

        controller.view.layoutIfNeeded()
        XCTAssertFalse(controller.view.hasAmbiguousLayout)
        XCTAssertFalse(scrollStack.hasAmbiguousLayout)
        XCTAssertGreaterThanOrEqual(levelControl.bounds.height, DGMobile.touchTarget)
        XCTAssertGreaterThanOrEqual(logView.bounds.height, 160)
        XCTAssertGreaterThanOrEqual(scrollStack.contentSize.height, controller.view.bounds.height)
        XCTAssertLessThanOrEqual(scrollStack.contentSize.width, controller.view.bounds.width + 1)
    }
}
