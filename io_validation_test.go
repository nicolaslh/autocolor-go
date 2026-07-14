package autocolor

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"golang.org/x/image/tiff"
)

func TestFormatFromExtension(t *testing.T) {
	tests := map[string]Format{
		"photo.jpg":  FormatJPEG,
		"photo.JPEG": FormatJPEG,
		"photo.png":  FormatPNG,
		"photo.tif":  FormatTIFF,
		"photo.TIFF": FormatTIFF,
	}
	for name, want := range tests {
		got, err := FormatFromExtension(name)
		if err != nil {
			t.Fatalf("FormatFromExtension(%q): %v", name, err)
		}
		if got != want {
			t.Fatalf("FormatFromExtension(%q) = %q; want %q", name, got, want)
		}
	}
	if _, err := FormatFromExtension("photo.webp"); err == nil {
		t.Fatal("FormatFromExtension accepted an unsupported extension")
	}
}

func TestEncodeValidation(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	tests := []struct {
		name    string
		img     image.Image
		options EncodeOptions
		want    string
	}{
		{"nil image", nil, EncodeOptions{Format: FormatPNG}, "nil image"},
		{"invalid depth", img, EncodeOptions{Format: FormatPNG, BitDepth: 12}, "bit depth"},
		{"16-bit JPEG", img, EncodeOptions{Format: FormatJPEG, BitDepth: 16}, "only 8-bit"},
		{"invalid JPEG quality", img, EncodeOptions{Format: FormatJPEG, BitDepth: 8, JPEGQuality: 101}, "quality"},
		{"invalid TIFF compression", img, EncodeOptions{Format: FormatTIFF, BitDepth: 16, TIFFCompression: tiff.LZW}, "compression"},
		{"invalid TIFF DPI", img, EncodeOptions{Format: FormatTIFF, BitDepth: 16, DPI: -1}, "DPI"},
		{"unknown format", img, EncodeOptions{Format: Format("webp"), BitDepth: 8}, "unsupported"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var dst bytes.Buffer
			err := Encode(&dst, test.img, test.options)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Encode() error = %v; want text %q", err, test.want)
			}
		})
	}
}
