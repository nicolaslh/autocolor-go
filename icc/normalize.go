package icc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	autocolor "github.com/nicolaslh/autocolor-go"
)

// NormalizeFileToSRGB converts an image with an explicit RGB source profile to
// a 16-bit sRGB TIFF. TIFF inputs are passed directly to LittleCMS; JPEG and PNG
// inputs are first copied losslessly into a high-precision TIFF container.
func NormalizeFileToSRGB(ctx context.Context, inputPath, outputTIFF, inputProfile string) error {
	if inputProfile == "" {
		return fmt.Errorf("icc: input profile is required for sRGB normalization")
	}
	if !isTIFF(outputTIFF) {
		return fmt.Errorf("icc: normalized output must use a .tif or .tiff extension")
	}
	tiffInput := inputPath
	if !isTIFF(inputPath) {
		in, err := os.Open(inputPath)
		if err != nil {
			return fmt.Errorf("icc: open input: %w", err)
		}
		img, _, decodeErr := autocolor.Decode(in)
		closeErr := in.Close()
		if decodeErr != nil {
			return decodeErr
		}
		if closeErr != nil {
			return fmt.Errorf("icc: close input: %w", closeErr)
		}
		raw, err := os.CreateTemp("", "autocolor-profiled-*.tif")
		if err != nil {
			return fmt.Errorf("icc: create profile intermediate: %w", err)
		}
		rawPath := raw.Name()
		defer os.Remove(rawPath)
		options := autocolor.DefaultEncodeOptions(autocolor.FormatTIFF)
		if err = autocolor.Encode(raw, img, options); err != nil {
			_ = raw.Close()
			return err
		}
		if err = raw.Close(); err != nil {
			return fmt.Errorf("icc: close profile intermediate: %w", err)
		}
		tiffInput = rawPath
	}

	converter := DefaultToSRGBConverter(inputProfile)
	return converter.Convert(ctx, tiffInput, outputTIFF)
}

// IsSupportedInput reports whether the file extension can be normalized by
// NormalizeFileToSRGB.
func IsSupportedInput(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".tif", ".tiff":
		return true
	default:
		return false
	}
}
