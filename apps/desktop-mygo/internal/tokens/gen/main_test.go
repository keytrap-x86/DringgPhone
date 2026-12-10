package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCanonicalSpecLoadsAndPassesWCAG(t *testing.T) {
	_, specPath, err := locateSpec("")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateSpec(spec); err != nil {
		t.Fatalf("validateSpec: %v", err)
	}
	if err := verifyContrast(spec); err != nil {
		t.Fatalf("verifyContrast: %v", err)
	}
}

func TestVerifyContrastRejectsLowContrastAccent(t *testing.T) {
	_, specPath, err := locateSpec("")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(specPath)
	if err != nil {
		t.Fatal(err)
	}
	// Make light accent low-contrast on white surface.
	spec.Colors.Shared["accent"] = colorPair{Light: "#cccccc", Dark: "#8db4ff"}
	if err := verifyContrast(spec); err == nil {
		t.Fatal("expected verifyContrast to reject low-contrast light accent")
	}
}

func TestGeneratedFilesMatchDiskAndContainNoViolet(t *testing.T) {
	root, specPath, err := locateSpec("")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(specPath)
	if err != nil {
		t.Fatal(err)
	}
	targets := []struct {
		rel string
		fn  func(*tokenSpec) ([]byte, error)
	}{
		{"apps/desktop-mygo/internal/tokens/tokens_gen.go", generateDesktopTokens},
		{"apps/desktop-mygo/internal/core/present/design.go", generateDesktopPresentDesign},
		{"apps/android/core-logic/src/main/kotlin/org/dringg/app/core/design/Tokens.kt", generateKotlinTokens},
		{"apps/apple-shared/Sources/DringgAppCore/DesignSystem/Colors.swift", generateSwiftColors},
		{"apps/apple-shared/Sources/DringgAppCore/DesignSystem/Tokens.swift", generateSwiftTokens},
	}
	for _, tgt := range targets {
		want, err := tgt.fn(spec)
		if err != nil {
			t.Fatalf("generate %s: %v", tgt.rel, err)
		}
		got, err := os.ReadFile(filepath.Join(root, tgt.rel))
		if err != nil {
			t.Fatalf("read %s: %v", tgt.rel, err)
		}
		if string(got) != string(want) {
			t.Errorf("%s is stale; run `go run ./internal/tokens/gen`", tgt.rel)
		}
		lower := strings.ToLower(string(got))
		for _, forbidden := range []string{"5746e0", "a69bff"} {
			if strings.Contains(lower, forbidden) {
				t.Errorf("%s contains residual violet token %s", tgt.rel, forbidden)
			}
		}
	}
}
