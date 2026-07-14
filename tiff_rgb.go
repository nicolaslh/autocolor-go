package autocolor

import (
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"os"

	"golang.org/x/image/tiff"
)

const (
	tiffTypeShort     = 3
	tiffTypeLong      = 4
	tiffTypeRational  = 5
	rgbTIFFDataOffset = 180
)

type rgbTIFFEntry struct {
	tag, dataType uint16
	count, value  uint32
}

func encodeRGBTIFF(w io.Writer, img image.Image, depth int, compression tiff.CompressionType, dpi int, background color.Color) error {
	bounds := img.Bounds()
	return encodeRGBTIFFStream(w, bounds.Dx(), bounds.Dy(), depth, compression, dpi, func(dst io.Writer) error {
		return writeRGBTIFFPixels(dst, img, depth, background)
	})
}

func encodeLinearRGBTIFF(ctx context.Context, w io.Writer, img *linearImage, depth int, options EncodeOptions) error {
	return encodeRGBTIFFStream(w, img.w, img.h, depth, options.TIFFCompression, options.DPI, func(dst io.Writer) error {
		return writeLinearRGBTIFFPixels(ctx, dst, img, depth, options.Background)
	})
}

func encodeRGBTIFFStream(w io.Writer, width, height, depth int, compression tiff.CompressionType, dpi int, writePixels func(io.Writer) error) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("empty image")
	}
	if compression != tiff.Uncompressed && compression != tiff.Deflate {
		return fmt.Errorf("TIFF encoder supports only uncompressed or deflate compression")
	}
	if dpi == 0 {
		dpi = 300
	}
	if dpi < 1 || uint64(dpi) > math.MaxUint32 {
		return fmt.Errorf("TIFF DPI must be in [1, %d]", uint64(math.MaxUint32))
	}
	bytesPerSample := depth / 8
	uncompressedSize := uint64(width) * uint64(height) * 3 * uint64(bytesPerSample)
	if uint64(width) > math.MaxUint32 || uint64(height) > math.MaxUint32 || uncompressedSize > math.MaxUint32-rgbTIFFDataOffset {
		return fmt.Errorf("RGB TIFF exceeds classic TIFF size limits")
	}

	compressionCode := uint16(1)
	dataSize := uncompressedSize
	var compressed *os.File
	if compression == tiff.Deflate {
		compressionCode = 8
		var err error
		compressed, err = os.CreateTemp("", "autocolor-rgb-tiff-*.deflate")
		if err != nil {
			return fmt.Errorf("create TIFF compression buffer: %w", err)
		}
		compressedPath := compressed.Name()
		defer func() {
			_ = compressed.Close()
			_ = os.Remove(compressedPath)
		}()
		zw := zlib.NewWriter(compressed)
		if err = writePixels(zw); err != nil {
			_ = zw.Close()
			return err
		}
		if err = zw.Close(); err != nil {
			return fmt.Errorf("compress TIFF pixels: %w", err)
		}
		info, err := compressed.Stat()
		if err != nil {
			return fmt.Errorf("stat TIFF compression buffer: %w", err)
		}
		dataSize = uint64(info.Size())
		if dataSize > math.MaxUint32-rgbTIFFDataOffset {
			return fmt.Errorf("compressed RGB TIFF exceeds classic TIFF size limits")
		}
		if _, err = compressed.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("rewind TIFF compression buffer: %w", err)
		}
	}

	if err := writeRGBTIFFHeader(w, uint32(width), uint32(height), uint16(depth), compressionCode, uint32(dataSize), uint32(dpi)); err != nil {
		return err
	}
	if compressed != nil {
		if _, err := io.Copy(w, compressed); err != nil {
			return fmt.Errorf("write compressed TIFF pixels: %w", err)
		}
		return nil
	}
	return writePixels(w)
}

func writeRGBTIFFHeader(w io.Writer, width, height uint32, depth, compression uint16, dataSize, dpi uint32) error {
	const entryCount = 12
	const ifdOffset = 8
	const ifdSize = 2 + entryCount*12 + 4
	const extraOffset = ifdOffset + ifdSize
	const bitsOffset = extraOffset
	const xResolutionOffset = bitsOffset + 3*2
	const yResolutionOffset = xResolutionOffset + 2*4
	const pixelOffset = yResolutionOffset + 2*4
	if pixelOffset != rgbTIFFDataOffset {
		panic("autocolor: inconsistent RGB TIFF data offset")
	}

	entries := [...]rgbTIFFEntry{
		{256, tiffTypeLong, 1, width},
		{257, tiffTypeLong, 1, height},
		{258, tiffTypeShort, 3, bitsOffset},
		{259, tiffTypeShort, 1, uint32(compression)},
		{262, tiffTypeShort, 1, 2},
		{273, tiffTypeLong, 1, pixelOffset},
		{277, tiffTypeShort, 1, 3},
		{278, tiffTypeLong, 1, height},
		{279, tiffTypeLong, 1, dataSize},
		{282, tiffTypeRational, 1, xResolutionOffset},
		{283, tiffTypeRational, 1, yResolutionOffset},
		{296, tiffTypeShort, 1, 2},
	}

	if n, err := w.Write([]byte{'I', 'I', 42, 0}); err != nil {
		return fmt.Errorf("write TIFF header: %w", err)
	} else if n != 4 {
		return fmt.Errorf("write TIFF header: %w", io.ErrShortWrite)
	}
	if err := binary.Write(w, binary.LittleEndian, uint32(ifdOffset)); err != nil {
		return fmt.Errorf("write TIFF directory offset: %w", err)
	}
	if err := binary.Write(w, binary.LittleEndian, uint16(entryCount)); err != nil {
		return fmt.Errorf("write TIFF directory count: %w", err)
	}
	for _, entry := range entries {
		if err := binary.Write(w, binary.LittleEndian, entry); err != nil {
			return fmt.Errorf("write TIFF directory: %w", err)
		}
	}
	if err := binary.Write(w, binary.LittleEndian, uint32(0)); err != nil {
		return fmt.Errorf("write TIFF next directory: %w", err)
	}
	if err := binary.Write(w, binary.LittleEndian, [3]uint16{depth, depth, depth}); err != nil {
		return fmt.Errorf("write TIFF sample depths: %w", err)
	}
	resolution := [2]uint32{dpi, 1}
	if err := binary.Write(w, binary.LittleEndian, resolution); err != nil {
		return fmt.Errorf("write TIFF X resolution: %w", err)
	}
	if err := binary.Write(w, binary.LittleEndian, resolution); err != nil {
		return fmt.Errorf("write TIFF Y resolution: %w", err)
	}
	return nil
}

func writeRGBTIFFPixels(w io.Writer, img image.Image, depth int, background color.Color) error {
	bounds := img.Bounds()
	bg := tiffBackground(background)
	row := make([]byte, bounds.Dx()*3*(depth/8))
	switch typed := img.(type) {
	case *image.NRGBA64:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			offset := 0
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				i := typed.PixOffset(x, y)
				c := color.NRGBA64{
					R: binary.BigEndian.Uint16(typed.Pix[i+0 : i+2]),
					G: binary.BigEndian.Uint16(typed.Pix[i+2 : i+4]),
					B: binary.BigEndian.Uint16(typed.Pix[i+4 : i+6]),
					A: binary.BigEndian.Uint16(typed.Pix[i+6 : i+8]),
				}
				offset = putRGBTIFFPixel(row, offset, depth, c, bg)
			}
			if err := writeRGBTIFFRow(w, row); err != nil {
				return err
			}
		}
		return nil
	case *image.NRGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			offset := 0
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				i := typed.PixOffset(x, y)
				c := color.NRGBA64{
					R: uint16(typed.Pix[i+0]) * 257,
					G: uint16(typed.Pix[i+1]) * 257,
					B: uint16(typed.Pix[i+2]) * 257,
					A: uint16(typed.Pix[i+3]) * 257,
				}
				offset = putRGBTIFFPixel(row, offset, depth, c, bg)
			}
			if err := writeRGBTIFFRow(w, row); err != nil {
				return err
			}
		}
		return nil
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		offset := 0
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBA64Model.Convert(img.At(x, y)).(color.NRGBA64)
			offset = putRGBTIFFPixel(row, offset, depth, c, bg)
		}
		if err := writeRGBTIFFRow(w, row); err != nil {
			return err
		}
	}
	return nil
}

func writeLinearRGBTIFFPixels(ctx context.Context, w io.Writer, img *linearImage, depth int, background color.Color) error {
	bg := tiffBackground(background)
	row := make([]byte, img.w*3*(depth/8))
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		offset := 0
		for x := 0; x < img.w; x++ {
			c := linearPixelToNRGBA64(img.pix[y*img.w+x], depth)
			offset = putRGBTIFFPixel(row, offset, depth, c, bg)
		}
		if err := writeRGBTIFFRow(w, row); err != nil {
			return err
		}
	}
	return nil
}

func linearPixelToNRGBA64(p pixel, depth int) color.NRGBA64 {
	r := linearToSRGB16(p.r)
	g := linearToSRGB16(p.g)
	b := linearToSRGB16(p.b)
	if depth == 8 {
		r = uint16((uint32(r)+128)/257) * 257
		g = uint16((uint32(g)+128)/257) * 257
		b = uint16((uint32(b)+128)/257) * 257
		a := uint16(math.Round(255*float64(clamp01f(p.a)))) * 257
		return color.NRGBA64{R: r, G: g, B: b, A: a}
	}
	return color.NRGBA64{
		R: r, G: g, B: b,
		A: uint16(math.Round(65535 * float64(clamp01f(p.a)))),
	}
}

func tiffBackground(background color.Color) color.NRGBA64 {
	if background == nil {
		return color.NRGBA64{R: 65535, G: 65535, B: 65535, A: 65535}
	}
	return color.NRGBA64Model.Convert(background).(color.NRGBA64)
}

func putRGBTIFFPixel(row []byte, offset, depth int, c, background color.NRGBA64) int {
	r, g, b := flattenNRGBA64(c, background)
	if depth == 16 {
		binary.LittleEndian.PutUint16(row[offset:offset+2], r)
		binary.LittleEndian.PutUint16(row[offset+2:offset+4], g)
		binary.LittleEndian.PutUint16(row[offset+4:offset+6], b)
		return offset + 6
	}
	row[offset+0] = uint8((uint32(r) + 128) / 257)
	row[offset+1] = uint8((uint32(g) + 128) / 257)
	row[offset+2] = uint8((uint32(b) + 128) / 257)
	return offset + 3
}

func writeRGBTIFFRow(w io.Writer, row []byte) error {
	n, err := w.Write(row)
	if err != nil {
		return fmt.Errorf("write TIFF pixels: %w", err)
	}
	if n != len(row) {
		return fmt.Errorf("write TIFF pixels: %w", io.ErrShortWrite)
	}
	return nil
}

func flattenNRGBA64(c, background color.NRGBA64) (uint16, uint16, uint16) {
	if c.A == 65535 {
		return c.R, c.G, c.B
	}
	if c.A == 0 {
		return background.R, background.G, background.B
	}
	a := float32(c.A) / 65535
	invA := 1 - a
	r := srgb16ToLinear[c.R]*a + srgb16ToLinear[background.R]*invA
	g := srgb16ToLinear[c.G]*a + srgb16ToLinear[background.G]*invA
	b := srgb16ToLinear[c.B]*a + srgb16ToLinear[background.B]*invA
	return linearToSRGB16(r), linearToSRGB16(g), linearToSRGB16(b)
}
