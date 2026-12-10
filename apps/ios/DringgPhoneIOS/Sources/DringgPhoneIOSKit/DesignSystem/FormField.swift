import DringgAppCore
import UIKit

/// A labelled form field: label above the control, optional hint and inline validation message below.
/// Updates the wrapped control's `accessibilityHint` and border styling when an error is shown or cleared
/// so VoiceOver announces validation errors on focus without overwriting `accessibilityLabel` or `accessibilityValue`.
@MainActor
public final class FormField: UIStackView {
    public let label = UILabel.dg(.label, color: DGColor.textSecondary)
    public let control: UIView
    private let baseAccessibilityHint: String?
    private let errorIcon = UIImageView(image: UIImage(systemName: "exclamationmark.circle.fill"))
    private let errorLabel = UILabel.dg(.caption, color: DGColor.stateError)
    private let errorRow = UIStackView()
    public let hint = UILabel.dg(.caption, color: DGColor.textSecondary)

    public init(title: String, control: UIView) {
        self.control = control
        self.baseAccessibilityHint = control.accessibilityHint
        super.init(frame: .zero)
        axis = .vertical
        spacing = DGSpace.s2
        label.text = title
        label.isAccessibilityElement = false
        errorIcon.tintColor = .dg(DGColor.stateError)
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

/// Bordered text field (spec: inputs use `border-strong`, `radius-sm`, at least 44 pt).
@MainActor
public final class FormTextField: UITextField {
    private var isInvalid = false

    public init(placeholder: String?, secure: Bool = false) {
        super.init(frame: .zero)
        borderStyle = .none
        backgroundColor = .dg(DGColor.surface)
        layer.borderWidth = 1
        layer.cornerRadius = DGRadius.sm
        updateBorderColor()
        font = DGFont.font(.body)
        adjustsFontForContentSizeCategory = true
        textColor = .dg(DGColor.text)
        autocapitalizationType = .none
        autocorrectionType = .no
        spellCheckingType = .no
        isSecureTextEntry = secure
        if let placeholder {
            attributedPlaceholder = NSAttributedString(string: placeholder, attributes: [.foregroundColor: UIColor.dg(DGColor.textTertiary)])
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

    private func updateBorderColor() {
        layer.borderColor = UIColor.dg(isInvalid ? DGColor.stateError : DGColor.borderStrong).resolvedColor(with: traitCollection).cgColor
    }

    public override func textRect(forBounds b: CGRect) -> CGRect { b.insetBy(dx: DGSpace.s3, dy: DGSpace.s2) }
    public override func editingRect(forBounds b: CGRect) -> CGRect {
        var r = b.insetBy(dx: DGSpace.s3, dy: DGSpace.s2)
        if rightView != nil { r.size.width -= DGMobile.touchTarget }
        return r
    }
    public override func placeholderRect(forBounds b: CGRect) -> CGRect { editingRect(forBounds: b) }
}
