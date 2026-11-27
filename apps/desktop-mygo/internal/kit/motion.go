package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// fade returns the color to draw now for target: it eases to target over
// tokens.MotionFast along tokens.Ease (motion.css:2-6), or is target at once
// under reduced motion. key tells the element's animated colors apart. The
// element must keep the same identity between frames (use Key when several
// instances share a place).
func fade(e ui.Element, env theme.Env, key string, target ui.Color) ui.Color {
	if env.ReduceMotion {
		return target
	}
	return e.AnimateColor(key, target, ui.Animation{Duration: tokens.MotionFast, Ease: tokens.Ease})
}

// pressScale returns the scale to draw now: 0.985 while pressed, 1 otherwise,
// eased over MotionFast; always 1 under reduced motion or for controls that
// must not move (native window and video geometry: pass pressed=false).
func pressScale(e ui.Element, env theme.Env, pressed bool) float32 {
	target := float32(1)
	if pressed && !env.ReduceMotion {
		target = env.PressScale()
	}
	if env.ReduceMotion {
		return 1
	}
	return e.AnimateWith("press", target, tokens.MotionFast, tokens.Ease)
}

// fadeValue is fade for a plain number (an opacity): it eases to target over
// tokens.MotionFast, or is target at once under reduced motion.
func fadeValue(e ui.Element, env theme.Env, key string, target float32) float32 {
	if env.ReduceMotion {
		return target
	}
	return e.AnimateWith(key, target, tokens.MotionFast, tokens.Ease)
}
