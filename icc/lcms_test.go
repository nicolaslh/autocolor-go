package icc

import (
	"context"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/tiff"
)

func TestConverterValidation(t *testing.T) {
	c := DefaultConverter("")
	err := c.Convert(context.Background(), "input.tif", "output.tif")
	if err == nil || !strings.Contains(err.Error(), "profile") {
		t.Fatalf("Convert() error = %v; want missing profile error", err)
	}

	c = DefaultConverter("printer.icc")
	err = c.Convert(context.Background(), "input.png", "output.tif")
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "tif") {
		t.Fatalf("Convert() error = %v; want TIFF error", err)
	}
}

func TestConverterIntegration(t *testing.T) {
	if _, err := exec.LookPath("tificc"); err != nil {
		t.Skip("tificc is not installed")
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "input.tif")
	output := filepath.Join(dir, "output.tif")
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 30), G: uint8(y * 30), B: 100, A: 255})
		}
	}
	if err = tiff.Encode(f, img, &tiff.Options{Compression: tiff.Deflate}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	c := DefaultConverter("*Lin2222")
	if err = c.Convert(context.Background(), input, output); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("converted TIFF is empty")
	}
}
