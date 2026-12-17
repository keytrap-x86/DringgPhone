import DringgAppCore
import UIKit

/// A labelled form field: label above the control, optional hint and inline validation message below.
/// Updates the wrapped control's `accessibilityHint` and border styling when an error is shown or cleared
/// so VoiceOver announces validation errors on focus without overwriting `accessibilityLabel` or `accessibilityValue`.
@MainActor
public final class FormField: UIStackView {
    public let label = UILabel.dg(.label, color: DGLiquidPalette.inkSecondary)
    public let control: UIView
    private let baseAccessibilityHint: String?
    private let errorIcon = UIImageView(image: UIImage(systemName: "exclamationmark.circle.fill"))
    private let errorLabel = UILabel.dg(.caption, color: DGLiquidPalette.missedText)
    private let errorRow = UIStackView()
    public let hint = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)

    public init(title: String, control: UIView) {
        self.control = control
        self.baseAccessibilityHint = control.accessibilityHint
        super.init(frame: .zero)
        axis = .vertical
        spacing = DGSpace.s2
        label.text = title
        label.isAccessibilityElement = false
        errorIcon.tintColor = DGLiquidPalette.missedText
        errorIcon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(textStyle: .caption1)
        errorIcon.setContentHuggingPriority(.required, for: .horizontal)
        errorRow.addArrangedSubview(errorIcon)
        errorRow.addArrangedSubview(errorLabel)
        errorRow.spacing = DGSpace.s1
        errorRow.alignment = .firstBaseline
        errorRow.isHidden = true
        hint.isHidden = true
        addArrangedSubview(label)
        addArrangedSubview(control)
        addArrangedSubview(hint)
        addArrangedSubview(errorRow)
        control.accessibilityLabel = control.accessibilityLabel ?? title
    }
    required init(coder: NSCoder) { fatalError("init(coder:) is not used") }

    public func setError(_ message: String?) {
        let trimmed = message?.isEmpty == true ? nil : message
        errorLabel.text = trimmed
        errorRow.isHidden = trimmed == nil
        if let trimmed {
            if let base = baseAccessibilityHint, !base.isEmpty {
                let sep = trimmed.hasSuffix(".") ? " " : ". "
                control.accessibilityHint = "\(trimmed)\(sep)\(base)"
            } else {
                control.accessibilityHint = trimmed
            }
        } else {
            control.accessibilityHint = baseAccessibilityHint
        }
        if let textField = control as? FormTextField {
            textField.setErrorState(trimmed != nil)
        }
    }

    public func setHint(_ text: String?) {
        hint.text = text
        hint.isHidden = text == nil
    }
}

/// Rounded text field (`radius = 12`, hairline border, accent on focus, red on error, at least 44 pt).
@MainActor
public final class FormTextField: UITextField {
    private var isInvalid = false

    public init(placeholder: String?, secure: Bool = false) {
        super.init(frame: .zero)
        borderStyle = .none
        backgroundColor = DGLiquidPalette.card
        layer.borderWidth = 1
        layer.cornerRadius = 12
        layer.cornerCurve = .continuous
        updateBorderColor()
        font = DGFont.font(.body)
        adjustsFontForContentSizeCategory = true
        textColor = DGLiquidPalette.inkPrimary
        autocapitalizationType = .none
        autocorrectionType = .no
        spellCheckingType = .no
        isSecureTextEntry = secure
        if let placeholder {
            attributedPlaceholder = NSAttributedString(string: placeholder, attributes: [.foregroundColor: DGLiquidPalette.inkTertiary])
        }
        heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: FormTextField, _: UITraitCollection) in
            self.updateBorderColor()
        }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    public func setErrorState(_ invalid: Bool) {
        isInvalid = invalid
        updateBorderColor()
    }

    public override func becomeFirstResponder() -> Bool {
        let ok = super.becomeFirstResponder()
        updateBorderColor()
        return ok
    }

    public override func resignFirstResponder() -> Bool {
        let ok = super.resignFirstResponder()
        updateBorderColor()
        return ok
    }

    private func updateBorderColor() {
        let highContrast = traitCollection.accessibilityContrast == .high
        let color: UIColor = if isInvalid {
            DGLiquidPalette.missedText
        } else if isFirstResponder {
            DGLiquidPalette.accent
        } else if highContrast {
            DGLiquidPalette.highContrastBorder
        } else {
            DGLiquidPalette.hairline
        }
        layer.borderWidth = (isInvalid || isFirstResponder || highContrast) ? 1.5 : 1
        layer.borderColor = color.resolvedColor(with: traitCollection).cgColor
    }

    public override func textRect(forBounds b: CGRect) -> CGRect { b.insetBy(dx: DGSpace.s3, dy: DGSpace.s2) }
    public override func editingRect(forBounds b: CGRect) -> CGRect {
        var r = b.insetBy(dx: DGSpace.s3, dy: DGSpace.s2)
        if rightView != nil { r.size.width -= DGMobile.touchTarget }
        return r
    }
    public override func placeholderRect(forBounds b: CGRect) -> CGRect { editingRect(forBounds: b) }
}

extension UITextField {
    /// Attaches a standard keyboard accessory toolbar with a localized Done button (for `.numberPad` / `.phonePad` fields).
    @MainActor
    public func addKeyboardDoneButton() {
        let bar = UIToolbar()
        bar.sizeToFit()
        let flex = UIBarButtonItem(barButtonSystemItem: .flexibleSpace, target: nil, action: nil)
        let done = UIBarButtonItem(title: L("Done"), primaryAction: UIAction { [weak self] _ in
            self?.resignFirstResponder()
        })
        done.style = .done
        bar.items = [flex, done]
        inputAccessoryView = bar
    }
}
