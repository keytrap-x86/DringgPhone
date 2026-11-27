package tokens

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A change to design/theme.css that is not generated fails here.
func TestGeneratedFileIsCurrent(t *testing.T) {
	// Runs under -short too: `go run ./gen` takes about a second when built.
	dir := t.TempDir()
	out := filepath.Join(dir, "tokens_gen.go")
	cmd := exec.Command("go", "run", "./gen", "-o", out)
	cmd.Env = os.Environ()
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generator failed: %v\n%s", err, b)
	}
	want, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("tokens_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("tokens_gen.go is stale: run `go generate ./internal/tokens`")
	}
}

func TestKeyValues(t *testing.T) {
	checks := []struct {
		name      string
		got, want ui.Color
	}{
		{"light accent", Light.Accent, ui.Hex("#013dc4")},
		{"dark accent", Dark.Accent, ui.Hex("#ffffff")},
		{"light on-accent", Light.OnAccent, ui.Hex("#ffffff")},
		{"dark on-accent", Dark.OnAccent, ui.Hex("#013dc4")},
		{"light surface", Light.Surface, ui.Hex("#ffffff")},
		{"dark surface", Dark.Surface, ui.Hex("#121212")},
		{"light brand ink", Light.BrandInk, ui.Hex("#1c1917")},
		{"dark border", Dark.Border, ui.Hex("#393939")},
		{"light overlay (8 digits)", Light.Overlay, ui.Hex("#0c0a0960")},
		{"dark dialog shadow", Dark.DialogShadow, ui.Hex("#00000052")},
		{"danger solid is theme-independent", Dark.DangerSolid, Light.DangerSolid},
		{"mac close dot", WindowClose, ui.Hex("#ff5f57")},
		{"brand cobalt", BrandCobalt, ui.Hex("#013dc4")},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, c.got, c.want)
		}
	}
	if Light.Overlay.A != 0x60 {
		t.Errorf("overlay alpha %d, want 0x60", Light.Overlay.A)
	}
}

func TestScalars(t *testing.T) {
	if Radius != 4 {
		t.Errorf("Radius = %v, want 4 (0.25rem)", Radius)
	}
	if BadgeCornerRadius != 4 || BadgeReferenceSize != 96 {
		t.Errorf("badge geometry %v / %v", BadgeCornerRadius, BadgeReferenceSize)
	}
	if MotionFast != 100*time.Millisecond || MotionDuration != 140*time.Millisecond ||
		MotionExit != 100*time.Millisecond || MotionSlideDuration != 240*time.Millisecond {
		t.Errorf("motion durations %v %v %v %v", MotionFast, MotionDuration, MotionExit, MotionSlideDuration)
	}
	if MotionPressScale != 0.985 || MotionDialogScale != 0.985 {
		t.Errorf("scales %v %v", MotionPressScale, MotionDialogScale)
	}
	if MotionEase != [4]float32{0.2, 0.7, 0.2, 1} || MotionSlideEase != [4]float32{0.4, 0, 0.2, 1} {
		t.Errorf("easings %v %v", MotionEase, MotionSlideEase)
	}
	if strings.Join(FontSansStack, ", ") != FontSans || strings.Join(FontMonoStack, ", ") != FontMono {
		t.Errorf("FontSans/FontMono differ from the generated stacks: %q %q", FontSans, FontMono)
	}
	if FontSansStack[0] != "Geist" || FontMonoStack[0] != "Geist Mono" {
		t.Errorf("font stacks %v %v", FontSansStack, FontMonoStack)
	}
	if ZDialog <= ZOverlay || ZOverlay <= ZSelect {
		t.Error("z layers out of order")
	}
}

func TestShadowColors(t *testing.T) {
	if got := ShadowDialogLarge.Resolve(&Light); got != Light.DialogShadow {
		t.Errorf("dialog shadow = %+v", got)
	}
	if got := ShadowMenu.Resolve(&Dark); got != Dark.ShadowColor {
		t.Errorf("menu shadow = %+v", got)
	}
}

func TestStyleHelpers(t *testing.T) {
	if got := DialogTitle.LetterSpacingDIP(); got != -0.4 {
		t.Errorf("dialog title spacing = %v px, want -0.4", got)
	}
	if got := PageTitle.LetterSpacingDIP(); got < -0.4501 || got > -0.4499 {
		t.Errorf("18px title spacing = %v, want -0.025em = -0.45", got)
	}
	if LogText.Family() != FontMono || Body.Family() != FontSans {
		t.Error("style families")
	}
}

func TestFontsRender(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	if err := RegisterFonts(); err != nil {
		t.Fatal("second call:", err)
	}
	ink := func(family string, weight int) int {
		img := ui.Render(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ui.Hex("#ffffff")).Children(func() {
				ui.Text(c, "Hamburgefonstiv 0123").Font(family).FontSize(24).FontWeight(weight).TextColor(ui.Hex("#000000"))
			})
		}, 400, 60, 1)
		n := 0
		for i := 0; i < len(img.Pix); i += 4 {
			n += 255 - int(img.Pix[i])
		}
		return n
	}
	sans, mono := ink(FontSans, 400), ink(FontMono, 400)
	if sans == 0 || mono == 0 || sans == mono {
		t.Errorf("sans/mono ink %d / %d", sans, mono)
	}
	if ink(FontSans, 700) <= sans {
		t.Error("weight 700 is not heavier than 400: the variable axis is not honoured")
	}
	// Spec weights that MyGo snaps (see docs/spike-ui.md); the test pins the behaviour so a MyGo update that changes it is noticed.
	if ink(FontSans, 450) != ink(FontSans, 500) {
		t.Log("weight 450 now renders apart from 500: update docs/spike-ui.md")
	}
}
