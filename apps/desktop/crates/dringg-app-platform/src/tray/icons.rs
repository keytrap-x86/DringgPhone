//! Tray status icons drawn in code (no image assets, no licence question): a disc or ring in the state colour of the
//! design tokens, with a shape that differs per state so colour is never the only carrier (the tooltip carries the
//! text). Pure; RUN (unit tests) on macOS and in the Linux container.
//!
//! | State | Glyph |
//! |---|---|
//! | all registered | filled green disc |
//! | connecting | amber ring |
//! | an account failed | red disc with a white bar |
//! | no accounts | thin grey ring |
//! | in a call | blue disc with a white centre dot |
//! | incoming call | blue disc inside a second blue ring |

use dringg_app_core::design::color;
use dringg_app_core::presentation::menu_bar::TrayState;

fn rgb(hex: u32) -> [u8; 3] {
    [(hex >> 16) as u8, (hex >> 8) as u8, hex as u8]
}

/// Coverage of a pixel by the glyph (0..=1, 4x4 supersampling) and whether that sample is "white detail".
fn sample(state: TrayState, x: f32, y: f32) -> (bool, bool) {
    // Unit coordinates: centre (0,0), radius 1 = half the icon.
    let r = (x * x + y * y).sqrt();
    let disc = r <= 0.82;
    let ring = |inner: f32, outer: f32| r <= outer && r >= inner;
    match state {
        TrayState::AllRegistered => (disc, false),
        TrayState::Connecting => (ring(0.52, 0.82), false),
        TrayState::NoAccounts => (ring(0.66, 0.82), false),
        TrayState::SomeFailed => (disc, disc && x.abs() <= 0.48 && y.abs() <= 0.13),
        TrayState::InCall => (disc, r <= 0.28),
        TrayState::Incoming => (r <= 0.6 || ring(0.78, 0.98), false),
    }
}

fn colour(state: TrayState) -> [u8; 3] {
    rgb(match state {
        TrayState::AllRegistered => color::STATE_OK.light,
        TrayState::Connecting => color::STATE_WARN.light,
        TrayState::SomeFailed => color::STATE_ERROR.light,
        TrayState::NoAccounts => color::STATE_ENDED.light,
        TrayState::InCall | TrayState::Incoming => color::STATE_INCOMING.light,
    })
}

/// Straight (not premultiplied) RGBA, row-major, `size * size * 4` bytes (tray-icon's `Icon::from_rgba`).
pub fn rgba(state: TrayState, size: u32) -> Vec<u8> {
    let c = colour(state);
    let n = size as usize;
    let mut out = Vec::with_capacity(n * n * 4);
    const SS: usize = 4;
    for py in 0..n {
        for px in 0..n {
            let (mut cover, mut white) = (0usize, 0usize);
            for sy in 0..SS {
                for sx in 0..SS {
                    let x = ((px * SS + sx) as f32 + 0.5) / (n * SS) as f32 * 2.0 - 1.0;
                    let y = ((py * SS + sy) as f32 + 0.5) / (n * SS) as f32 * 2.0 - 1.0;
                    let (inside, detail) = sample(state, x, y);
                    cover += inside as usize;
                    white += (inside && detail) as usize;
                }
            }
            let a = cover * 255 / (SS * SS);
            let w = if cover == 0 { 0.0 } else { white as f32 / cover as f32 };
            let mix = |ch: u8| (ch as f32 * (1.0 - w) + 255.0 * w).round() as u8;
            out.extend_from_slice(&[mix(c[0]), mix(c[1]), mix(c[2]), a as u8]);
        }
    }
    out
}

/// ARGB32 in network byte order (StatusNotifierItem `IconPixmap`, ksni `Icon::data`).
pub fn argb_be(state: TrayState, size: u32) -> Vec<u8> {
    rgba(state, size).as_chunks::<4>().0.iter().flat_map(|p| [p[3], p[0], p[1], p[2]]).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_state_has_a_distinct_icon_with_transparent_corners() {
        let imgs: Vec<Vec<u8>> = TrayState::ALL.iter().map(|s| rgba(*s, 32)).collect();
        for (i, img) in imgs.iter().enumerate() {
            assert_eq!(img.len(), 32 * 32 * 4);
            assert_eq!(img[3], 0, "top-left corner transparent");
            assert!(img.as_chunks::<4>().0.iter().any(|p| p[3] == 255), "some opaque pixels");
            for other in &imgs[i + 1..] {
                assert_ne!(img, other, "distinct");
            }
        }
        // Shape, not only colour: with the colour channels dropped the alpha masks still differ (except the two that
        // share the full disc, which differ in their white detail).
        let alpha = |s| rgba(s, 16).as_chunks::<4>().0.iter().map(|p| p[3]).collect::<Vec<_>>();
        assert_ne!(alpha(TrayState::Connecting), alpha(TrayState::NoAccounts));
        assert_ne!(alpha(TrayState::AllRegistered), alpha(TrayState::Incoming));
    }

    #[test]
    fn argb_is_rgba_reordered() {
        let a = rgba(TrayState::InCall, 8);
        let b = argb_be(TrayState::InCall, 8);
        assert_eq!(a.len(), b.len());
        assert_eq!(&b[..4], &[a[3], a[0], a[1], a[2]]);
    }
}
