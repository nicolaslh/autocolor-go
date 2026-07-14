package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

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
	clahe := flag.Bool("clahe", false, "enable conservative local contrast enhancement")
	quality := flag.Int("quality", 95, "JPEG quality (1-100)")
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

	if *profile == "" {
		format, err := autocolor.FormatFromExtension(*output)
		if err != nil {
			return err
		}
		options := autocolor.DefaultEncodeOptions(format)
		options.JPEGQuality = *quality
		report, err := processor.ProcessFile(ctx, *input, *output, options)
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
	report, err := processor.ProcessFile(ctx, *input, tmpName, autocolor.DefaultEncodeOptions(autocolor.FormatTIFF))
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
	fmt.Printf("white balance gains: R %.3f, G %.3f, B %.3f; exposure: %.4f..%.4f\n",
		r.RedGain, r.GreenGain, r.BlueGain, r.BlackPoint, r.WhitePoint)
}

func isTIFF(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".tif" || ext == ".tiff" || ext == ".TIF" || ext == ".TIFF"
}
