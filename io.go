package autocolor

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/tiff"
)

type Format string

const (
	FormatJPEG Format = "jpeg"
	FormatPNG  Format = "png"
	FormatTIFF Format = "tiff"
)

type EncodeOptions struct {
	Format      Format
	JPEGQuality int
	// BitDepth is 8 or 16. Zero selects 16 for TIFF and 8 for JPEG/PNG.
	BitDepth int
	// TIFFCompression accepts tiff.Uncompressed or tiff.Deflate.
	TIFFCompression tiff.CompressionType
	// PreserveAlpha keeps a fourth channel in TIFF output. By default, TIFF
	// output is flattened onto Background in linear light for print workflows.
	PreserveAlpha bool
	// DPI sets flattened RGB TIFF X/Y resolution metadata. Zero selects 300 DPI.
	DPI int
	// Background is used when flattening TIFF alpha. Nil selects opaque white.
	Background color.Color
}

func DefaultEncodeOptions(format Format) EncodeOptions {
	depth := 8
	if format == FormatTIFF {
		depth = 16
	}
	return EncodeOptions{
		Format: format, JPEGQuality: 95, BitDepth: depth, TIFFCompression: tiff.Deflate,
		DPI: 300, Background: color.White,
	}
}

// Decode reads JPEG, PNG, or TIFF data. The returned format is the decoder's format name.
func Decode(r io.Reader) (image.Image, string, error) {
	img, format, err := image.Decode(r)
	if err != nil {
		return nil, "", fmt.Errorf("autocolor: decode image: %w", err)
	}
	return img, format, nil
}

func Encode(w io.Writer, img image.Image, options EncodeOptions) error {
	if img == nil {
		return fmt.Errorf("autocolor: cannot encode a nil image")
	}
	depth, err := outputBitDepth(options.Format, options.BitDepth)
	if err != nil {
		return err
	}
	if depth == 16 {
		img = imageToNRGBA64(img)
	} else {
		img = imageToNRGBA(img)
	}
	switch options.Format {
	case FormatJPEG:
		if depth != 8 {
			return fmt.Errorf("autocolor: JPEG output supports only 8-bit samples")
		}
		quality := options.JPEGQuality
		if quality == 0 {
			quality = 95
		}
		if quality < 1 || quality > 100 {
			return fmt.Errorf("autocolor: JPEG quality must be in [1, 100]")
		}
		err = jpeg.Encode(w, img, &jpeg.Options{Quality: quality})
	case FormatPNG:
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		err = enc.Encode(w, img)
	case FormatTIFF:
		compression := options.TIFFCompression
		if compression != tiff.Uncompressed && compression != tiff.Deflate {
			return fmt.Errorf("autocolor: TIFF encoder supports only uncompressed or deflate compression")
		}
		if options.PreserveAlpha {
			err = tiff.Encode(w, img, &tiff.Options{Compression: compression})
		} else {
			err = encodeRGBTIFF(w, img, depth, compression, options.DPI, options.Background)
		}
	default:
		return fmt.Errorf("autocolor: unsupported output format %q", options.Format)
	}
	if err != nil {
		return fmt.Errorf("autocolor: encode %s: %w", options.Format, err)
	}
	return nil
}

func FormatFromExtension(name string) (Format, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return FormatJPEG, nil
	case ".png":
		return FormatPNG, nil
	case ".tif", ".tiff":
		return FormatTIFF, nil
	default:
		return "", fmt.Errorf("autocolor: cannot infer output format from %q", name)
	}
}

// ProcessFile is the one-call file API. It writes atomically when input and output
// are on the same filesystem.
func (p *Processor) ProcessFile(ctx context.Context, inputPath, outputPath string, options EncodeOptions) (Report, error) {
	var report Report
	in, err := os.Open(inputPath)
	if err != nil {
		return report, fmt.Errorf("autocolor: open input: %w", err)
	}
	src, _, decodeErr := Decode(in)
	closeErr := in.Close()
	if decodeErr != nil {
		return report, decodeErr
	}
	if closeErr != nil {
		return report, fmt.Errorf("autocolor: close input: %w", closeErr)
	}
	if options.Format == "" {
		options.Format, err = FormatFromExtension(outputPath)
		if err != nil {
			return report, err
		}
	}

	depth, err := outputBitDepth(options.Format, options.BitDepth)
	if err != nil {
		return report, err
	}
	directRGBTIFF := options.Format == FormatTIFF && !options.PreserveAlpha
	var dst image.Image
	var work *linearImage
	if directRGBTIFF {
		work, report, err = p.processLinear(ctx, src)
	} else if depth == 16 {
		dst, report, err = p.ProcessWithReport16(ctx, src)
	} else {
		dst, report, err = p.ProcessWithReport(ctx, src)
	}
	if err != nil {
		return report, err
	}
	dir := filepath.Dir(outputPath)
	tmp, err := os.CreateTemp(dir, ".autocolor-*")
	if err != nil {
		return report, fmt.Errorf("autocolor: create output: %w", err)
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if directRGBTIFF {
		err = encodeLinearRGBTIFF(ctx, tmp, work, depth, options)
		if err != nil {
			err = fmt.Errorf("autocolor: encode %s: %w", options.Format, err)
		}
	} else {
		err = Encode(tmp, dst, options)
	}
	if err != nil {
		return report, err
	}
	if err = tmp.Sync(); err != nil {
		return report, fmt.Errorf("autocolor: sync output: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return report, fmt.Errorf("autocolor: close output: %w", err)
	}
	if err = os.Rename(tmpName, outputPath); err != nil {
		return report, fmt.Errorf("autocolor: replace output: %w", err)
	}
	ok = true
	return report, nil
}

func outputBitDepth(format Format, requested int) (int, error) {
	if requested == 0 {
		if format == FormatTIFF {
			return 16, nil
		}
		return 8, nil
	}
	if requested != 8 && requested != 16 {
		return 0, fmt.Errorf("autocolor: output bit depth must be 8 or 16")
	}
	if format == FormatJPEG && requested != 8 {
		return 0, fmt.Errorf("autocolor: JPEG output supports only 8-bit samples")
	}
	return requested, nil
}

func imageToNRGBA(src image.Image) image.Image {
	if _, ok := src.(*image.NRGBA); ok {
		return src
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
		}
	}
	return dst
}

func imageToNRGBA64(src image.Image) image.Image {
	if _, ok := src.(*image.NRGBA64); ok {
		return src
	}
	b := src.Bounds()
	dst := image.NewNRGBA64(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.SetNRGBA64(x, y, color.NRGBA64Model.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA64))
		}
	}
	return dst
}
