import DringgAppCore
import Foundation
import Testing
import UIKit
@testable import DringgPhoneIOSKit

@Suite @MainActor
struct MasterDeviceNoticeTests {
    private func descendants(_ view: UIView) -> [UIView] { [view] + view.subviews.flatMap(descendants) }
    private func visible(_ view: UIView) -> Bool {
        if view.isHidden { return false }
        return view.superview.map(visible) ?? true
    }

    @Test func noticeActionsRemainAccountScopedAndReflectPendingState() throws {
        let view = MasterDeviceNoticeView()
        var received = 0
        view.onReceiveHere = { received += 1 }
        view.apply(accountTitle: nil, notice: HostedMasterNotice(destination: .otherDevice("Work PC", .desktop),
                   pending: false, canReceiveHere: true, canUseAutomatic: true))
        let receive = try #require(descendants(view).compactMap { $0 as? UIButton }.first { $0.accessibilityIdentifier == "receive-calls-here" })
        let options = try #require(descendants(view).compactMap { $0 as? UIButton }.first { $0.accessibilityIdentifier == "master-device-options" })
        #expect(!receive.isHidden && !options.isHidden)
        receive.sendActions(for: .touchUpInside); #expect(received == 1)
        let reset = try #require(options.menu?.children.first as? UIAction)
        #expect(reset.identifier.rawValue == "automatic-master" && reset.title == "Use automatic selection")
        #expect(options.showsMenuAsPrimaryAction)
        #expect(descendants(view).compactMap { $0 as? UIButton }.count == 2, "automatic selection lives in the options menu")
        view.apply(accountTitle: nil, notice: HostedMasterNotice(destination: .otherDevice("Work PC", .desktop),
                   pending: true, canReceiveHere: false, canUseAutomatic: false))
        #expect(receive.isHidden && options.isHidden)
        #expect(descendants(view).compactMap { $0 as? UIActivityIndicatorView }.contains { $0.isAnimating })
        #expect(descendants(view).compactMap { $0 as? UILabel }.contains { $0.text == "Calls on Work PC" })
        view.apply(accountTitle: nil, notice: HostedMasterNotice(destination: .unknown, pending: false, canReceiveHere: false, canUseAutomatic: false,
                   unavailableReason: "A long reconnect explanation must not enlarge this row."))
        #expect(receive.isHidden && options.isHidden)
        let labels = descendants(view).compactMap { $0 as? UILabel }.filter { visible($0) }
        #expect(labels.count == 1 && labels.first?.text == "Reconnecting…")
    }

    @Test func narrowFrenchNoticeWrapsLongDeviceNamesWithoutClipping() throws {
        try AppLanguage.with("fr") {
            let notices: [(String, HostedMasterNotice)] = [
                ("other", HostedMasterNotice(destination: .otherDevice("PC du bureau", .desktop), pending: false, canReceiveHere: true, canUseAutomatic: true)),
                ("long", HostedMasterNotice(destination: .otherDevice("Ordinateur principal du bureau – très long nom", .desktop), pending: false, canReceiveHere: true, canUseAutomatic: true)),
                ("here", HostedMasterNotice(destination: .thisDevice("iPhone de test"), pending: false, canReceiveHere: true, canUseAutomatic: true)),
                ("unknown", HostedMasterNotice(destination: .unknown, pending: false, canReceiveHere: false, canUseAutomatic: false)),
            ]
            for (theme, style) in [("light", UIUserInterfaceStyle.light), ("dark", .dark)] {
                for (name, notice) in notices {
                    let view = MasterDeviceNoticeView()
                    view.overrideUserInterfaceStyle = style; view.apply(accountTitle: nil, notice: notice)
                    let fitting = view.systemLayoutSizeFitting(CGSize(width: 344, height: UIView.layoutFittingCompressedSize.height),
                        withHorizontalFittingPriority: .required, verticalFittingPriority: .fittingSizeLevel)
                    view.frame = CGRect(origin: .zero, size: fitting)
                    let controller = UIViewController(); controller.view.backgroundColor = .dg(DGColor.bg)
                    let window: UIWindow
                    if let scene = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first { window = UIWindow(windowScene: scene) }
                    else { window = UIWindow(frame: view.bounds) }
                    window.overrideUserInterfaceStyle = style; window.frame = UIScreen.main.bounds; window.rootViewController = controller
                    controller.view.addSubview(view); view.translatesAutoresizingMaskIntoConstraints = false
                    NSLayoutConstraint.activate([view.leadingAnchor.constraint(equalTo: controller.view.leadingAnchor, constant: 20),
                        view.topAnchor.constraint(equalTo: controller.view.topAnchor, constant: 20),
                        view.widthAnchor.constraint(equalToConstant: 344), view.heightAnchor.constraint(equalToConstant: fitting.height)])
                    window.makeKeyAndVisible(); window.layoutIfNeeded(); view.layoutIfNeeded()
                    RunLoop.main.run(until: Date().addingTimeInterval(0.1))
                    #expect(fitting.width == 344 && fitting.height >= 40)
                    if name != "long" {
                        #expect(fitting.height <= (name == "unknown" ? 48 : 64))
                    }
                    #expect(!view.hasAmbiguousLayout)
                    let buttons = descendants(view).compactMap { $0 as? UIButton }.filter { visible($0) }
                    #expect(buttons.count == (name == "unknown" ? 0 : name == "here" ? 1 : 2))
                    for button in buttons { #expect(button.bounds.height >= DGMobile.touchTarget) }
                    if name == "long" {
                        let label = try #require(descendants(view).compactMap { $0 as? UILabel }.first { $0.text == "Appels sur Ordinateur principal du bureau – très long nom" })
                        #expect(label.numberOfLines == 0 && label.lineBreakMode == .byWordWrapping)
                        #expect(label.accessibilityLabel == label.text)
                    }
                    let format = UIGraphicsImageRendererFormat.default(); format.opaque = true
                    let renderer = UIGraphicsImageRenderer(bounds: view.bounds, format: format)
                    let png = renderer.pngData {
                        UIColor.dg(DGColor.bg).resolvedColor(with: view.traitCollection).setFill(); $0.fill(view.bounds)
                        view.layer.render(in: $0.cgContext)
                    }
                    let directory = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
                        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
                        .appendingPathComponent("build/master-device-notice-tests", isDirectory: true)
                    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
                    try png.write(to: directory.appendingPathComponent("ios-master-compact-\(theme)-\(name).png"))
                    window.isHidden = true
                }
            }
        }
    }

    @Test func accessibilityExtraLargeWrapsAllLabelsAndStacksActionsBelow() throws {
        try AppLanguage.with("fr") {
            let view = MasterDeviceNoticeView()
            view.traitOverrides.preferredContentSizeCategory = .accessibilityExtraLarge
            view.updateTraitsIfNeeded()
            view.apply(
                accountTitle: "compte.principal@serveur-sip.exemple.org",
                notice: HostedMasterNotice(
                    destination: .otherDevice("Ordinateur principal du bureau – très long nom", .desktop),
                    pending: false,
                    canReceiveHere: true,
                    canUseAutomatic: true,
                    failure: "Impossible de modifier la destination des appels. Vérifiez la connexion et réessayez."
                )
            )
            let fitting = view.systemLayoutSizeFitting(
                CGSize(width: 320, height: UIView.layoutFittingCompressedSize.height),
                withHorizontalFittingPriority: .required,
                verticalFittingPriority: .fittingSizeLevel
            )
            view.frame = CGRect(origin: .zero, size: fitting)
            view.layoutIfNeeded()
            #expect(fitting.width == 320 && fitting.height > 64)
            #expect(!view.hasAmbiguousLayout)
            func insideButton(_ v: UIView) -> Bool {
                var cur = v.superview
                while let s = cur {
                    if s is UIButton { return true }
                    cur = s.superview
                }
                return false
            }
            let labels = descendants(view).compactMap { $0 as? UILabel }.filter { visible($0) && !insideButton($0) }
            #expect(labels.count == 3)
            for label in labels {
                #expect(label.numberOfLines == 0)
                #expect(label.lineBreakMode == .byWordWrapping)
            }
            let receive = try #require(descendants(view).compactMap { $0 as? UIButton }.first { $0.accessibilityIdentifier == "receive-calls-here" })
            let options = try #require(descendants(view).compactMap { $0 as? UIButton }.first { $0.accessibilityIdentifier == "master-device-options" })
            #expect(receive.bounds.height >= DGMobile.touchTarget)
            #expect(options.bounds.height >= DGMobile.touchTarget)
            let outerStack = try #require(view.subviews.first as? UIStackView)
            #expect(outerStack.axis == .vertical)
        }
    }
}
