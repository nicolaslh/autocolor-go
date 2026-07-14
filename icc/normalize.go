package icc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	autocolor "github.com/nicolaslh/autocolor-go"
	"golang.org/x/image/tiff"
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
		options.PreserveAlpha = true
		options.TIFFCompression = tiff.Uncompressed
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

// NormalizeEmbeddedToSRGB extracts the image's embedded profile and converts
// the image to a 16-bit sRGB TIFF. It returns ErrNoEmbeddedProfile when the
// source has no profile.
func NormalizeEmbeddedToSRGB(ctx context.Context, inputPath, outputTIFF string) error {
	profile, err := ExtractEmbeddedProfile(inputPath)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "autocolor-embedded-*.icc")
	if err != nil {
		return fmt.Errorf("icc: create embedded profile file: %w", err)
	}
	profilePath := f.Name()
	defer os.Remove(profilePath)
	if _, err = f.Write(profile); err != nil {
		_ = f.Close()
		return fmt.Errorf("icc: write embedded profile: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("icc: close embedded profile: %w", err)
	}
	return NormalizeFileToSRGB(ctx, inputPath, outputTIFF, profilePath)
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
