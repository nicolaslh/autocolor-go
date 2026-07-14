package autocolor

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
	"testing"

	"golang.org/x/image/tiff"
)

func TestRGBTIFFMetadataAndLinearAlphaFlattening(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	src.SetNRGBA64(0, 0, color.NRGBA64{R: 65535, A: 32768})
	src.SetNRGBA64(1, 0, color.NRGBA64{R: 12345, G: 23456, B: 34567, A: 65535})

	for _, compression := range []tiff.CompressionType{tiff.Uncompressed, tiff.Deflate} {
		t.Run(map[tiff.CompressionType]string{tiff.Uncompressed: "uncompressed", tiff.Deflate: "deflate"}[compression], func(t *testing.T) {
			var encoded bytes.Buffer
			options := EncodeOptions{Format: FormatTIFF, BitDepth: 16, TIFFCompression: compression}
			if err := Encode(&encoded, src, options); err != nil {
				t.Fatal(err)
			}

			entries := readTestTIFFEntries(t, encoded.Bytes())
			if got := testTIFFShort(t, encoded.Bytes(), entries[258], 0); got != 16 {
				t.Fatalf("bits per sample = %d; want 16", got)
			}
			if got := testTIFFShort(t, encoded.Bytes(), entries[277], 0); got != 3 {
				t.Fatalf("samples per pixel = %d; want 3", got)
			}
			if _, ok := entries[338]; ok {
				t.Fatal("default RGB TIFF unexpectedly contains an ExtraSamples alpha tag")
			}
			if got := testTIFFShort(t, encoded.Bytes(), entries[296], 0); got != 2 {
				t.Fatalf("resolution unit = %d; want inches", got)
			}
			for _, tag := range []uint16{282, 283} {
				numerator, denominator := testTIFFRational(t, encoded.Bytes(), entries[tag])
				if numerator != 300 || denominator != 1 {
					t.Fatalf("resolution tag %d = %d/%d; want 300/1", tag, numerator, denominator)
				}
			}

			decoded, err := tiff.Decode(bytes.NewReader(encoded.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			first := color.RGBA64Model.Convert(decoded.At(0, 0)).(color.RGBA64)
			if first.R != 65535 || first.G < 48000 || first.B < 48000 || first.A != 65535 {
				t.Fatalf("linear-light flattened pixel = %+v; want red over white", first)
			}
			second := color.RGBA64Model.Convert(decoded.At(1, 0)).(color.RGBA64)
			if second != (color.RGBA64{R: 12345, G: 23456, B: 34567, A: 65535}) {
				t.Fatalf("opaque pixel = %+v; want source values", second)
			}
		})
	}
}

func TestTIFFPreserveAlphaOptIn(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(0, 0, 1, 1))
	src.SetNRGBA64(0, 0, color.NRGBA64{R: 50000, G: 30000, B: 10000, A: 20000})
	options := DefaultEncodeOptions(FormatTIFF)
	options.PreserveAlpha = true
	var encoded bytes.Buffer
	if err := Encode(&encoded, src, options); err != nil {
		t.Fatal(err)
	}
	entries := readTestTIFFEntries(t, encoded.Bytes())
	if got := testTIFFShort(t, encoded.Bytes(), entries[277], 0); got != 4 {
		t.Fatalf("samples per pixel = %d; want 4", got)
	}
	if _, ok := entries[338]; !ok {
		t.Fatal("alpha-preserving TIFF has no ExtraSamples tag")
	}
	decoded, err := tiff.Decode(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	got := color.NRGBA64Model.Convert(decoded.At(0, 0)).(color.NRGBA64)
	if got != src.NRGBA64At(0, 0) {
		t.Fatalf("decoded pixel = %+v; want %+v", got, src.NRGBA64At(0, 0))
	}
}

func TestLinearTIFFEncodingMatchesImagePath(t *testing.T) {
	linear := patternedLinearImage(17, 11)
	for _, depth := range []int{8, 16} {
		for _, compression := range []tiff.CompressionType{tiff.Uncompressed, tiff.Deflate} {
			name := fmt.Sprintf("%d-bit/compression_%d", depth, compression)
			t.Run(name, func(t *testing.T) {
				options := EncodeOptions{
					Format: FormatTIFF, BitDepth: depth, TIFFCompression: compression,
					DPI: 300, Background: color.NRGBA64{R: 50000, G: 40000, B: 30000, A: 65535},
				}
				var imagePath bytes.Buffer
				if depth == 16 {
					img, err := linear.nrgba64(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					if err = Encode(&imagePath, img, options); err != nil {
						t.Fatal(err)
					}
				} else {
					img, err := linear.nrgba(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					if err = Encode(&imagePath, img, options); err != nil {
						t.Fatal(err)
					}
				}

				var direct bytes.Buffer
				if err := encodeLinearRGBTIFF(context.Background(), &direct, linear, depth, options); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(direct.Bytes(), imagePath.Bytes()) {
					t.Fatal("linear TIFF encoding differs from image-based encoding")
				}
			})
		}
	}
}

type testTIFFEntry struct {
	dataType uint16
	count    uint32
	value    [4]byte
}

func readTestTIFFEntries(t *testing.T, data []byte) map[uint16]testTIFFEntry {
	t.Helper()
	if len(data) < 8 || string(data[:2]) != "II" {
		t.Fatal("test helper supports only little-endian TIFF")
	}
	reader := bytes.NewReader(data)
	ifdOffset := binary.LittleEndian.Uint32(data[4:8])
	if _, err := reader.Seek(int64(ifdOffset), io.SeekStart); err != nil {
		t.Fatal(err)
	}
	var count uint16
	if err := binary.Read(reader, binary.LittleEndian, &count); err != nil {
		t.Fatal(err)
	}
	entries := make(map[uint16]testTIFFEntry, count)
	for range int(count) {
		var raw [12]byte
		if _, err := io.ReadFull(reader, raw[:]); err != nil {
			t.Fatal(err)
		}
		var value [4]byte
		copy(value[:], raw[8:12])
		entries[binary.LittleEndian.Uint16(raw[0:2])] = testTIFFEntry{
			dataType: binary.LittleEndian.Uint16(raw[2:4]),
			count:    binary.LittleEndian.Uint32(raw[4:8]),
			value:    value,
		}
	}
	return entries
}

func testTIFFShort(t *testing.T, data []byte, entry testTIFFEntry, index int) uint16 {
	t.Helper()
	if entry.dataType != tiffTypeShort || index < 0 || uint32(index) >= entry.count {
		t.Fatalf("invalid SHORT entry: %+v index %d", entry, index)
	}
	if entry.count <= 2 {
		return binary.LittleEndian.Uint16(entry.value[index*2 : index*2+2])
	}
	offset := int(binary.LittleEndian.Uint32(entry.value[:])) + index*2
	if offset < 0 || offset+2 > len(data) {
		t.Fatal("SHORT entry points outside TIFF")
	}
	return binary.LittleEndian.Uint16(data[offset : offset+2])
}

func testTIFFRational(t *testing.T, data []byte, entry testTIFFEntry) (uint32, uint32) {
	t.Helper()
	if entry.dataType != tiffTypeRational || entry.count != 1 {
		t.Fatalf("invalid RATIONAL entry: %+v", entry)
	}
	offset := int(binary.LittleEndian.Uint32(entry.value[:]))
	if offset < 0 || offset+8 > len(data) {
		t.Fatal("RATIONAL entry points outside TIFF")
	}
	return binary.LittleEndian.Uint32(data[offset : offset+4]), binary.LittleEndian.Uint32(data[offset+4 : offset+8])
}
