import Foundation

/// The MOBILE token set of docs/specifications/ui-design-system.md (sections 2, 3, 8, 12 and the layout table), for the
/// iOS app. Plain values only; the UIKit app builds `UIFont` / constraints from them. Colours, radii, spacing, stroke,
/// motion and elevation do not differ between desktop and mobile in the spec, so the desktop tokens (`DGColor`,
/// `DGSpace`, `DGRadius`, ...) are used unchanged. Values are points (1 pt == 1 spec unit; the spec's `dp` values
/// apply to Android and are not used here except where the spec gives one number for "mobile").
public enum DGMobile {
    /// Spec section 2 and 12: touch targets are at least 44 pt on iOS.
    public static let touchTarget: CGFloat = 44
    /// `size-row-mobile`: list rows.
    public static let row: CGFloat = 56
    /// `size-icon` mobile glyph box.
    public static let icon: CGFloat = 20
    /// `size-icon` for call controls.
    public static let callControlIcon: CGFloat = 24
    /// Account status pill height on mobile (spec section 8).
    public static let pillHeight: CGFloat = 24
    /// Dial pad key, at least 72 x 56 pt (spec section 8).
    public static let dialKeyMinimum = CGSize(width: 72, height: 56)
    /// In-call controls in a 3 x 2 grid, each at least 56 (spec layout table).
    public static let callControlMinimum: CGFloat = 56
    /// Incoming-call banner buttons: at least 48 on mobile (spec section 8).
    public static let bannerButtonMinimum: CGFloat = 48
    /// Mobile layout: single column with 16 pt gutters.
    public static let gutter: CGFloat = 16
    /// Tablet uses the wide two-pane layout from this width (pt).
    public static let tabletBreakpoint: CGFloat = 600
    /// Tab bar entries in order (spec layout table).
    public static let tabBarItems = ["Dial", "Calls", "History", "Settings"]

    /// iOS Dynamic Type text styles the spec maps the roles to (spec section 3). The spec gives no mapping for `label`.
    public enum DynamicTypeStyle: String, Sendable, Hashable {
        case caption1, body, headline, title2, largeTitle
    }

    public struct TypeStyle: Sendable, Hashable {
        public let name: String
        public let size: CGFloat
        public let lineHeight: CGFloat
        public let weight: DGFontWeight
        public let tabularFigures: Bool
        public let dynamicType: DynamicTypeStyle?

        public static let caption = TypeStyle(name: "caption", size: 12, lineHeight: 16, weight: .regular, tabularFigures: false, dynamicType: .caption1)
        public static let label = TypeStyle(name: "label", size: 13, lineHeight: 18, weight: .medium, tabularFigures: false, dynamicType: nil)
        public static let body = TypeStyle(name: "body", size: 16, lineHeight: 22, weight: .regular, tabularFigures: false, dynamicType: .body)
        public static let title = TypeStyle(name: "title", size: 17, lineHeight: 24, weight: .semibold, tabularFigures: false, dynamicType: .headline)
        public static let heading = TypeStyle(name: "heading", size: 22, lineHeight: 28, weight: .semibold, tabularFigures: false, dynamicType: .title2)
        public static let display = TypeStyle(name: "display", size: 34, lineHeight: 40, weight: .regular, tabularFigures: true, dynamicType: .largeTitle)
        public static let all: [TypeStyle] = [.caption, .label, .body, .title, .heading, .display]
    }
}
