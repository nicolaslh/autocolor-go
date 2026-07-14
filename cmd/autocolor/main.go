package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/nicolaslh/autocolor-go"
	"github.com/nicolaslh/autocolor-go/icc"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "autocolor:", err)
		os.Exit(1)
	}
}

func run() error {
	input := flag.String("input", "", "input JPEG, PNG, or TIFF")
	output := flag.String("output", "", "output JPEG, PNG, or TIFF")
	profile := flag.String("icc", "", "printer ICC profile; enables CMYK TIFF output through tificc")
	inputProfile := flag.String("input-icc", "", "explicit RGB input ICC profile; normalizes input to sRGB through tificc")
	clahe := flag.Bool("clahe", false, "enable conservative local contrast enhancement")
	quality := flag.Int("quality", 95, "JPEG quality (1-100)")
	depth := flag.Int("depth", 0, "output bit depth: 8 or 16 (default: TIFF 16, JPEG/PNG 8)")
	flag.Parse()
	if *input == "" || *output == "" {
		return fmt.Errorf("both -input and -output are required")
	}
	if *profile != "" && !isTIFF(*output) {
		return fmt.Errorf("ICC conversion requires a .tif or .tiff output")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	config := autocolor.DefaultConfig()
	config.CLAHE.Enabled = *clahe
	processor, err := autocolor.New(config)
	if err != nil {
		return err
	}
	inputPath := *input
	if *inputProfile != "" {
		inputPath, err = normalizeToSRGB(ctx, *input, *inputProfile)
		if err != nil {
			return err
		}
		defer os.Remove(inputPath)
	} else {
		normalizedPath, normalizeErr := normalizeToSRGB(ctx, *input, "")
		switch {
		case normalizeErr == nil:
			inputPath = normalizedPath
			defer os.Remove(inputPath)
		case errors.Is(normalizeErr, icc.ErrNoEmbeddedProfile):
			// Images without an embedded profile are interpreted as sRGB.
		default:
			return normalizeErr
		}
	}

	if *profile == "" {
		format, err := autocolor.FormatFromExtension(*output)
		if err != nil {
			return err
		}
		options := autocolor.DefaultEncodeOptions(format)
		options.JPEGQuality = *quality
		if *depth != 0 {
			options.BitDepth = *depth
		}
		report, err := processor.ProcessFile(ctx, inputPath, *output, options)
		if err != nil {
			return err
		}
		printReport(report)
		return nil
	}

	tmp, err := os.CreateTemp("", "autocolor-rgb-*.tif")
	if err != nil {
		return fmt.Errorf("create intermediate TIFF: %w", err)
	}
	tmpName := tmp.Name()
	if err = tmp.Close(); err != nil {
		return err
	}
	defer os.Remove(tmpName)
	report, err := processor.ProcessFile(ctx, inputPath, tmpName, autocolor.DefaultEncodeOptions(autocolor.FormatTIFF))
	if err != nil {
		return err
	}
	converter := icc.DefaultConverter(*profile)
	if err = converter.Convert(ctx, tmpName, *output); err != nil {
		return err
	}
	printReport(report)
	return nil
}

func printReport(r autocolor.Report) {
	fmt.Printf("white balance gains: R %.3f, G %.3f, B %.3f (confidence %.3f); exposure: %.4f..%.4f\n",
		r.RedGain, r.GreenGain, r.BlueGain, r.WhiteBalanceConfidence, r.BlackPoint, r.WhitePoint)
}

func isTIFF(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".tif" || ext == ".tiff"
}

func normalizeToSRGB(ctx context.Context, inputPath, inputProfile string) (string, error) {
	if !icc.IsSupportedInput(inputPath) {
		return "", fmt.Errorf("input ICC normalization does not support %q", filepath.Ext(inputPath))
	}
	srgbFile, err := os.CreateTemp("", "autocolor-srgb-*.tif")
	if err != nil {
		return "", fmt.Errorf("create sRGB intermediate: %w", err)
	}
	srgbPath := srgbFile.Name()
	if err = srgbFile.Close(); err != nil {
		_ = os.Remove(srgbPath)
		return "", err
	}
	_ = os.Remove(srgbPath)
	if inputProfile == "" {
		err = icc.NormalizeEmbeddedToSRGB(ctx, inputPath, srgbPath)
	} else {
		err = icc.NormalizeFileToSRGB(ctx, inputPath, srgbPath, inputProfile)
	}
	if err != nil {
		_ = os.Remove(srgbPath)
		return "", err
	}
	return srgbPath, nil
}
