import Foundation

/// Level meter (spec 7): 4 pt bar on `surface-sunken`; fill `ok` to -12 dBFS, `warn` to -3, `error` above.
public enum LevelMath {
    public static let floorDB = -60.0
    /// Fill fraction over [-60, 0] dBFS, clamped.
    public static func fraction(dB: Double) -> Double { min(1, max(0, (dB - floorDB) / -floorDB)) }
    public static func color(dB: Double) -> ColorToken { dB <= -12 ? DGColor.stateOk : (dB <= -3 ? DGColor.stateWarn : DGColor.stateError) }
}
