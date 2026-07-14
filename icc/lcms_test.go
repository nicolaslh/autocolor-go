package icc

import (
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	autocolor "github.com/nicolaslh/autocolor-go"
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

func TestNormalizeFileValidation(t *testing.T) {
	err := NormalizeFileToSRGB(context.Background(), "input.png", "output.tif", "")
	if err == nil || !strings.Contains(err.Error(), "input profile") {
		t.Fatalf("NormalizeFileToSRGB() error = %v; want input profile error", err)
	}
	if IsSupportedInput("input.webp") {
		t.Fatal("WebP unexpectedly reported as supported")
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
	c := DefaultConverter("*sRGB")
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
	if err = validateTIFFStructure(output); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizePNGIntegration(t *testing.T) {
	if _, err := exec.LookPath("tificc"); err != nil {
		t.Skip("tificc is not installed")
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "input.png")
	output := filepath.Join(dir, "output.tif")
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA64(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetNRGBA64(x, y, color.NRGBA64{R: uint16(x * 8000), G: uint16(y * 8000), B: 30000, A: 65535})
		}
	}
	if err = autocolor.Encode(f, img, autocolor.EncodeOptions{Format: autocolor.FormatPNG, BitDepth: 16}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = NormalizeFileToSRGB(context.Background(), input, output, "*sRGB"); err != nil {
		t.Fatal(err)
	}
	out, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := autocolor.Decode(out)
	_ = out.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, nrgba64 := decoded.(*image.NRGBA64)
	_, rgba64 := decoded.(*image.RGBA64)
	if !nrgba64 && !rgba64 {
		t.Fatalf("normalized output type = %T; want a 16-bit RGB image", decoded)
	}
}

func TestCMYKIntegration(t *testing.T) {
	if _, err := exec.LookPath("tificc"); err != nil {
		t.Skip("tificc is not installed")
	}
	profile := os.Getenv("AUTOCOLOR_TEST_CMYK_PROFILE")
	if profile == "" {
		const macOSGenericCMYK = "/System/Library/ColorSync/Profiles/Generic CMYK Profile.icc"
		if _, err := os.Stat(macOSGenericCMYK); err == nil {
			profile = macOSGenericCMYK
		}
	}
	if profile == "" {
		t.Skip("no CMYK test profile configured")
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "input.tif")
	output := filepath.Join(dir, "output.tif")
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA64(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetNRGBA64(x, y, color.NRGBA64{R: uint16(x * 8000), G: uint16(y * 8000), B: 20000, A: 65535})
		}
	}
	if err = tiff.Encode(f, img, &tiff.Options{Compression: tiff.Deflate}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	c := DefaultConverter(profile)
	if err = c.Convert(context.Background(), input, output); err != nil {
		t.Fatal(err)
	}
	if got := readTIFFTag(t, output, 262); got != 5 {
		t.Fatalf("photometric interpretation = %d; want CMYK (5)", got)
	}
	if got := readTIFFTag(t, output, 258); got != 16 {
		t.Fatalf("bits per sample = %d; want 16", got)
	}
	if got := readTIFFTag(t, output, 277); got != 4 {
		t.Fatalf("samples per pixel = %d; want 4", got)
	}
}

func readTIFFTag(t *testing.T, path string, wanted uint16) uint32 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var header [8]byte
	if _, err = io.ReadFull(f, header[:]); err != nil {
		t.Fatal(err)
	}
	var order binary.ByteOrder
	if string(header[0:2]) == "II" {
		order = binary.LittleEndian
	} else {
		order = binary.BigEndian
	}
	if _, err = f.Seek(int64(order.Uint32(header[4:8])), io.SeekStart); err != nil {
		t.Fatal(err)
	}
	var countBytes [2]byte
	if _, err = io.ReadFull(f, countBytes[:]); err != nil {
		t.Fatal(err)
	}
	var entry [12]byte
	for range int(order.Uint16(countBytes[:])) {
		if _, err = io.ReadFull(f, entry[:]); err != nil {
			t.Fatal(err)
		}
		if order.Uint16(entry[0:2]) != wanted {
			continue
		}
		typeID := order.Uint16(entry[2:4])
		count := order.Uint32(entry[4:8])
		valueBytes := entry[8:12]
		if (typeID == 3 && count > 2) || (typeID == 4 && count > 1) {
			valueBytes = make([]byte, 4)
			if _, err = f.ReadAt(valueBytes, int64(order.Uint32(entry[8:12]))); err != nil {
				t.Fatal(err)
			}
		}
		switch typeID {
		case 3:
			return uint32(order.Uint16(valueBytes[0:2]))
		case 4:
			return order.Uint32(valueBytes[0:4])
		default:
			t.Fatalf("unsupported TIFF tag type %d", typeID)
		}
	}
	t.Fatalf("TIFF tag %d not found", wanted)
	return 0
}
