import AVKit
import DringgAppCore
import DringgKit
import Foundation
import Testing
import UIKit
@testable import DringgPhoneIOSKit

@Suite @MainActor
struct AccessibilityPrimitivesTests {
    private func descendants(_ view: UIView) -> [UIView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func makeTestEnvironment(session: FakeSession = FakeSession()) -> (AppEnvironment, StubEngine) {
        let engine = StubEngine()
        var config = LaunchConfiguration(nullAudio: true)
        config.loopbackCallKit = true
        let env = AppEnvironment(config: config, engineFactory: { engine }, secrets: InMemorySecretStore(), audioSession: session)
        return (env, engine)
    }

    private func waitFor(_ condition: () -> Bool) async {
        for _ in 0..<200 where !condition() {
            try? await Task.sleep(for: .milliseconds(5))
        }
    }

    private func flushObservation() async {
        for _ in 0..<20 {
            await Task.yield()
        }
    }

    // MARK: DesignSystem primitives

    @Test func designSystemSectionHeadingAppliesUppercaseDynamicTypeAndHeaderTrait() {
        let heading = UILabel.dgSectionHeading("Status")
        #expect(heading.text == "STATUS")
        #expect(heading.adjustsFontForContentSizeCategory)
        #expect(heading.accessibilityTraits.contains(.header))
    }

    @Test func designSystemFormFieldExposesPersistentLabelWithoutDuplicateVoiceOverStop() {
        let input = FormTextField(placeholder: "Example")
        let field = FormField(title: "Server", control: input)
        #expect(field.label.text == "Server")
        #expect(!field.label.isHidden)
        #expect(!field.label.isAccessibilityElement)
        #expect(input.accessibilityLabel == "Server")
        #expect(input.adjustsFontForContentSizeCategory)

        let customInput = UITextField()
        customInput.accessibilityLabel = "Custom name"
        let customField = FormField(title: "Ignored title", control: customInput)
        #expect(customField.label.text == "Ignored title")
        #expect(customInput.accessibilityLabel == "Custom name")
    }

    @Test func designSystemSwitchRowMatchesSwitchAccessibleNameToVisibleLabel() throws {
        let toggle = UISwitch()
        let row = UIStackView.dgSwitchRow(title: "Use the push gateway", toggle: toggle)
        let label = try #require(row.arrangedSubviews.compactMap { $0 as? UILabel }.first)
        #expect(label.text == "Use the push gateway")
        #expect(!label.isAccessibilityElement)
        #expect(toggle.accessibilityLabel == "Use the push gateway")
    }

    @Test func designSystemTableCellAccessibilityHelpersSetButtonTraitsAndActions() {
        let actionCell = UITableViewCell(style: .default, reuseIdentifier: nil)
        actionCell.configureInteractiveActionAccessibility(label: "Call", hint: "Places a call.", identifier: "contact-call")
        #expect(actionCell.isAccessibilityElement)
        #expect(actionCell.accessibilityTraits.contains(.button))
        #expect(actionCell.accessibilityLabel == "Call")
        #expect(actionCell.accessibilityHint == "Places a call.")
        #expect(actionCell.accessibilityIdentifier == "contact-call")

        let summaryCell = UITableViewCell(style: .default, reuseIdentifier: nil)
        summaryCell.accessibilityElements = [UILabel()]
        let retry = UIAccessibilityCustomAction(name: "Try Again") { _ in true }
        summaryCell.configureInteractiveSummaryAccessibility(
            label: "1003@pbx, Offline",
            hint: "Edits the account.",
            customActions: [retry]
        )
        #expect(summaryCell.accessibilityElements == nil)
        #expect(summaryCell.isAccessibilityElement)
        #expect(summaryCell.accessibilityTraits == .button)
        #expect(summaryCell.accessibilityLabel == "1003@pbx, Offline")
        #expect(summaryCell.accessibilityHint == "Edits the account.")
        #expect(summaryCell.accessibilityCustomActions?.map(\.name) == ["Try Again"])
    }

    // MARK: MasterDeviceNoticeView

    @Test func masterDeviceNoticeReceiveButtonMatchesVisibleTitleAndPreservesIdentifier() throws {
        let view = MasterDeviceNoticeView()
        view.apply(
            accountTitle: nil,
            notice: HostedMasterNotice(destination: .otherDevice("Work PC", .desktop), pending: false, canReceiveHere: true, canUseAutomatic: true)
        )
        let receive = try #require(descendants(view).compactMap { $0 as? UIButton }.first { $0.accessibilityIdentifier == "receive-calls-here" })
        #expect(receive.configuration?.title == "Receive here")
        let accessibleName = receive.accessibilityLabel ?? receive.configuration?.title
        #expect(accessibleName?.hasPrefix("Receive here") == true)
        #expect(receive.accessibilityLabel != "Receive calls here")
    }

    // MARK: BackgroundCallsViewController & DiagnosticsViewController

    @Test func backgroundCallsExposesMatchingSwitchNameAndHeaderTraits() throws {
        let (env, _) = makeTestEnvironment()
        let vc = BackgroundCallsViewController(env: env)
        vc.loadViewIfNeeded()

        let switches = descendants(vc.view).compactMap { $0 as? UISwitch }
        let enabledSwitch = try #require(switches.first)
        #expect(enabledSwitch.accessibilityLabel == "Enable background calls")

        let labels = descendants(vc.view).compactMap { $0 as? UILabel }
        for expected in ["SERVER CERTIFICATE", "STATUS"] {
            let heading = try #require(labels.first { $0.text == expected })
            #expect(heading.accessibilityTraits.contains(.header))
        }
    }

    @Test func diagnosticsSectionHeadingsExposeHeaderTrait() throws {
        let (env, _) = makeTestEnvironment()
        let vc = DiagnosticsViewController(env: env)
        vc.loadViewIfNeeded()

        let labels = descendants(vc.view).compactMap { $0 as? UILabel }
        for expected in ["ENGINE LOG LEVEL", "NETWORK", "ACCOUNTS", "PUSH", "ENGINE LOG"] {
            let heading = try #require(labels.first { $0.text == expected })
            #expect(heading.accessibilityTraits.contains(.header))
        }
    }

    // MARK: TransferViewController & ContactEditorViewController

    @Test func transferViewControllerWrapsDestinationInFormField() throws {
        let engine = StubEngine()
        let store = AppStore(factory: { engine })
        let model = TransferSheetModel(store: store, callID: CallID(rawValue: 1), remoteName: "Alice")
        let vc = TransferViewController(model: model)
        vc.loadViewIfNeeded()

        let formField = try #require(descendants(vc.view).compactMap { $0 as? FormField }.first)
        #expect(formField.label.text == "Transfer to")
        #expect(!formField.label.isHidden)
        #expect(!formField.label.isAccessibilityElement)

        let textField = try #require(descendants(formField).compactMap { $0 as? FormTextField }.first)
        #expect(textField.accessibilityLabel == "Transfer to")
    }

    @Test func contactEditorWrapsFieldsInFormFieldAndMarksActionRowsAsButtons() throws {
        let (env, _) = makeTestEnvironment()
        let contact = Contact(name: "Alice", address: "600", email: "alice@example.com", notes: "Reception")
        let vc = ContactEditorViewController(env: env, contact: contact, onCall: { _ in })
        vc.loadViewIfNeeded()

        let expectedFields: [(row: Int, title: String, identifier: String)] = [
            (0, "Name", "contact-name"),
            (1, "Phone number or SIP address", "contact-address"),
            (2, "Email (optional)", "contact-email"),
            (3, "Notes (optional)", "contact-notes"),
        ]
        for item in expectedFields {
            let cell = vc.tableView(vc.tableView, cellForRowAt: IndexPath(row: item.row, section: 0))
            let formField = try #require(descendants(cell.contentView).compactMap { $0 as? FormField }.first)
            #expect(formField.label.text == item.title)
            #expect(!formField.label.isHidden)
            #expect(!formField.label.isAccessibilityElement)
            let input = try #require(descendants(formField).first { $0.accessibilityIdentifier == item.identifier })
            #expect(input.accessibilityLabel == item.title)
        }

        let expectedActions: [(row: Int, title: String, identifier: String?)] = [
            (0, "Call", "contact-call"),
            (1, "Copy Number or Address", nil),
            (2, "Delete contact", nil),
        ]
        for action in expectedActions {
            let cell = vc.tableView(vc.tableView, cellForRowAt: IndexPath(row: action.row, section: 1))
            #expect(cell.isAccessibilityElement)
            #expect(cell.accessibilityTraits.contains(.button))
            #expect(cell.accessibilityLabel == action.title)
            if let identifier = action.identifier {
                #expect(cell.accessibilityIdentifier == identifier)
            }
        }
    }

    // MARK: SettingsViewController

    @Test func settingsAccountRowExposesButtonSummaryHintAndConditionalRetryAction() async throws {
        let (env, engine) = makeTestEnvironment()
        await env.store.start()
        let saveError = await env.store.saveAccount(StoredAccount(username: "1003", domain: "pbx"), password: "secret")
        #expect(saveError == nil)
        let aid = AccountID(rawValue: 1)

        engine.continuation.yield(.registration(accountID: aid, state: .failed, sipStatus: 403, reason: "Forbidden"))
        await waitFor { env.store.state.accounts[aid]?.registration == .failed }

        let vc = SettingsViewController(env: env)
        vc.loadViewIfNeeded()
        await flushObservation()

        let failedCell = vc.tableView(vc.tableView, cellForRowAt: IndexPath(row: 0, section: 0))
        #expect(failedCell.accessibilityElements == nil)
        #expect(failedCell.isAccessibilityElement)
        #expect(failedCell.accessibilityTraits == .button)
        #expect(failedCell.accessibilityHint == "Edits the account.")
        #expect(failedCell.accessibilityLabel?.contains("1003@pbx") == true)
        #expect(failedCell.accessibilityCustomActions?.map(\.name) == ["Try Again"])

        engine.continuation.yield(.registration(accountID: aid, state: .registered, sipStatus: 200, reason: "OK"))
        await waitFor { env.store.state.accounts[aid]?.registration == .registered }
        await flushObservation()

        let registeredCell = vc.tableView(vc.tableView, cellForRowAt: IndexPath(row: 0, section: 0))
        #expect(registeredCell.isAccessibilityElement)
        #expect(registeredCell.accessibilityTraits == .button)
        #expect(registeredCell.accessibilityHint == "Edits the account.")
        #expect(registeredCell.accessibilityCustomActions == nil)

        await env.store.shutdown()
    }

    // MARK: InCallViewController

    @Test func inCallExposesDTMFValueAndNonOverlappingAudioRouteAccessibility() async throws {
        let session = FakeSession()
        session.route = AudioRouteSnapshot(speakerActive: false, hasExternalRoutes: false)
        let (env, engine) = makeTestEnvironment(session: session)
        await env.store.start()

        let aid = AccountID(rawValue: 1)
        let cid = CallID(rawValue: 1)
        engine.continuation.yield(.callState(callID: cid, accountID: aid, state: .active, direction: .outgoing, remoteURI: "sip:600@pbx", sipStatus: 200, reason: ""))
        engine.continuation.yield(.callMedia(callID: cid, state: .active, srtpActive: true, codec: "opus"))
        await waitFor { env.store.state.calls[cid]?.mediaState == .active }

        let vc = InCallViewController(env: env)
        vc.loadViewIfNeeded()
        await flushObservation()

        let tonesLabel = try #require(descendants(vc.view).compactMap { $0 as? UILabel }.first { $0.accessibilityLabel == "Tones sent" })
        #expect(tonesLabel.accessibilityValue == nil)

        vc.showKeypadForScreenshot("123#")
        #expect(tonesLabel.text == "123#")
        #expect(tonesLabel.accessibilityValue == "123#")

        vc.showKeypadForScreenshot("")
        #expect(tonesLabel.accessibilityValue == nil)

        let routePicker = try #require(descendants(vc.view).compactMap { $0 as? AVRoutePickerView }.first)
        let speakerButton = try #require(routePicker.superview?.subviews.compactMap { $0 as? CircleButton }.first)

        #expect(routePicker.isHidden)
        #expect(speakerButton.isAccessibilityElement)

        session.route = AudioRouteSnapshot(speakerActive: false, hasExternalRoutes: true)
        env.audio.refreshRoute()
        await flushObservation()

        #expect(!routePicker.isHidden)
        #expect(!speakerButton.isAccessibilityElement)

        await env.store.shutdown()
    }

    // MARK: Phase 2 Liquid Glass accessibility & ergonomics

    @Test func decorativeAvatarsAndBadgesHideFromVoiceOver() {
        let avatar = MonogramAvatarView(size: 38, style: .tinted)
        avatar.configure(name: "Alice Martin")
        #expect(!avatar.isAccessibilityElement)
        #expect(avatar.accessibilityElementsHidden)

        let badge = SettingsIconBadgeView(symbol: "stethoscope", tint: DGLiquidPalette.accent)
        #expect(!badge.isAccessibilityElement)
        #expect(badge.accessibilityElementsHidden)
    }

    @Test func glassPillDrawsBorderOnSelfLayerAndClampsCornerRadius() {
        let pill = GlassPillView(style: .adaptive)
        pill.frame = CGRect(x: 0, y: 0, width: 240, height: 96)
        pill.layoutIfNeeded()
        #expect(pill.layer.borderWidth > 0)
        #expect(pill.layer.borderColor != nil)
        #expect(pill.layer.cornerRadius <= 22)
        let blur = pill.subviews.compactMap { $0 as? UIVisualEffectView }.first
        #expect(blur?.layer.borderWidth == 0)
    }

    @Test func settingsIconRowExposesCombinedSummaryLabelAndButtonTrait() async throws {
        let (env, _) = makeTestEnvironment()
        let vc = SettingsViewController(env: env)
        vc.loadViewIfNeeded()
        await flushObservation()

        let bgRow = vc.tableView(vc.tableView, cellForRowAt: IndexPath(row: 0, section: 1))
        #expect(bgRow.isAccessibilityElement)
        #expect(bgRow.accessibilityTraits == .button)
        #expect(bgRow.accessibilityLabel?.contains("Background calls") == true)
        #expect(bgRow.accessibilityLabel?.contains("Off") == true)
        #expect(bgRow.accessibilityHint?.isEmpty == false)

        let diagRow = vc.tableView(vc.tableView, cellForRowAt: IndexPath(row: 2, section: 3))
        #expect(diagRow.isAccessibilityElement)
        #expect(diagRow.accessibilityTraits == .button)
        #expect(diagRow.accessibilityLabel == "Diagnostics")
        #expect(diagRow.accessibilityHint?.isEmpty == false)
    }

    @Test func dialPadDisablesZeroLongPressOnDarkStageAndCancelsTouchesOnKeypad() throws {
        let dtmfPad = DialPadView(darkStage: true)
        let dtmfZero = try #require(descendants(dtmfPad).compactMap { $0 as? DialKeyButton }.first { $0.digit == "0" })
        #expect(dtmfZero.accessibilityHint == nil)
        let dtmfLP = try #require(dtmfZero.gestureRecognizers?.compactMap { $0 as? UILongPressGestureRecognizer }.first)
        #expect(!dtmfLP.isEnabled)
        #expect(dtmfLP.cancelsTouchesInView)

        let keypad = DialPadView(darkStage: false)
        keypad.onLongZero = {}
        let kpZero = try #require(descendants(keypad).compactMap { $0 as? DialKeyButton }.first { $0.digit == "0" })
        #expect(kpZero.accessibilityHint == "Touch and hold to type plus.")
        let kpLP = try #require(kpZero.gestureRecognizers?.compactMap { $0 as? UILongPressGestureRecognizer }.first)
        #expect(kpLP.isEnabled)
        #expect(kpLP.cancelsTouchesInView)
    }

    @Test func accountStatusPanelPreservesSubviewsOnUnchangedRender() async throws {
        let (env, _) = makeTestEnvironment()
        await env.store.start()
        _ = await env.store.saveAccount(StoredAccount(username: "1003", domain: "pbx"), password: "secret")

        let panel = AccountStatusPanel(env: env)
        panel.render()
        let firstSnapshot = panel.arrangedSubviews
        #expect(!firstSnapshot.isEmpty)
        panel.render()
        #expect(panel.arrangedSubviews.count == firstSnapshot.count)
        for (a, b) in zip(firstSnapshot, panel.arrangedSubviews) {
            #expect(a === b)
        }
        await env.store.shutdown()
    }

    @Test func numberPadFieldsAttachKeyboardDoneToolbarAndFormsTrackDirtyState() throws {
        let (env, _) = makeTestEnvironment()
        let formVC = AccountFormViewController(env: env, editing: nil)
        formVC.loadViewIfNeeded()
        #expect(!formVC.isDirty)

        let textFields = descendants(formVC.view).compactMap { $0 as? UITextField }
        let padFields = textFields.filter { $0.keyboardType == .numberPad || $0.keyboardType == .phonePad }
        #expect(padFields.count == 2)
        for tf in padFields {
            #expect(tf.inputAccessoryView is UIToolbar)
        }

        let editorVC = ContactEditorViewController(env: env, contact: nil, onCall: { _ in })
        editorVC.loadViewIfNeeded()
        #expect(!editorVC.isDirty)
        #expect(!editorVC.isModalInPresentation)
        let nameCell = editorVC.tableView(editorVC.tableView, cellForRowAt: IndexPath(row: 0, section: 0))
        let nameField = try #require(descendants(nameCell.contentView).compactMap { $0 as? UITextField }.first { $0.accessibilityIdentifier == "contact-name" })
        nameField.text = "Alice"
        nameField.sendActions(for: .editingChanged)
        #expect(editorVC.isDirty)
        #expect(editorVC.isModalInPresentation)

        let bgVC = BackgroundCallsViewController(env: env)
        bgVC.loadViewIfNeeded()
        #expect(!bgVC.isDirty)
        let bgSwitch = try #require(descendants(bgVC.view).compactMap { $0 as? UISwitch }.first)
        bgSwitch.isOn.toggle()
        bgSwitch.sendActions(for: .valueChanged)
        #expect(bgVC.isDirty)
    }
}
