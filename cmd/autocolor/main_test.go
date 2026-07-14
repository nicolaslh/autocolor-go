package main

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/nicolaslh/autocolor-go/icc"
)

func TestNormalizeToSRGBFallsBackOnlyWhenProfileIsAbsent(t *testing.T) {
	input := filepath.Join(t.TempDir(), "input.png")
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err = normalizeToSRGB(context.Background(), input, ""); !errors.Is(err, icc.ErrNoEmbeddedProfile) {
		t.Fatalf("automatic normalization error = %v; want ErrNoEmbeddedProfile", err)
	}
	missingProfile := filepath.Join(t.TempDir(), "missing.icc")
	if _, err = normalizeToSRGB(context.Background(), input, missingProfile); err == nil || errors.Is(err, icc.ErrNoEmbeddedProfile) {
		t.Fatalf("explicit normalization error = %v; want explicit profile failure", err)
	}
}

func TestNormalizeToSRGBRejectsUnsupportedInput(t *testing.T) {
	if _, err := normalizeToSRGB(context.Background(), "input.webp", ""); err == nil {
		t.Fatal("normalizeToSRGB accepted WebP")
	}
	if !isTIFF("OUTPUT.TIFF") || isTIFF("output.png") {
		t.Fatal("isTIFF extension detection is incorrect")
	}
}
