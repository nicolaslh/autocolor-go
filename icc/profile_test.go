package icc

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractJPEGProfileReassemblesChunks(t *testing.T) {
	profile := testICCProfile(256)
	var data bytes.Buffer
	data.Write([]byte{0xff, 0xd8})
	writeJPEGICCChunk(t, &data, profile[140:], 2, 2)
	writeJPEGICCChunk(t, &data, profile[:140], 1, 2)
	data.Write([]byte{0xff, 0xd9})

	path := writeTestImage(t, "profile.jpg", data.Bytes())
	got, err := ExtractEmbeddedProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, profile) {
		t.Fatal("extracted JPEG profile does not match the embedded profile")
	}
}

func TestExtractPNGProfile(t *testing.T) {
	profile := testICCProfile(192)
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(profile); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	var data bytes.Buffer
	data.WriteString("\x89PNG\r\n\x1a\n")
	writePNGChunk(t, &data, "iCCP", append([]byte("test profile\x00\x00"), compressed.Bytes()...))
	writePNGChunk(t, &data, "IEND", nil)

	path := writeTestImage(t, "profile.png", data.Bytes())
	got, err := ExtractEmbeddedProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, profile) {
		t.Fatal("extracted PNG profile does not match the embedded profile")
	}
}

func TestExtractTIFFProfile(t *testing.T) {
	profile := testICCProfile(160)
	var data bytes.Buffer
	data.WriteString("II\x2a\x00")
	_ = binary.Write(&data, binary.LittleEndian, uint32(8))
	_ = binary.Write(&data, binary.LittleEndian, uint16(1))
	_ = binary.Write(&data, binary.LittleEndian, uint16(34675))
	_ = binary.Write(&data, binary.LittleEndian, uint16(7))
	_ = binary.Write(&data, binary.LittleEndian, uint32(len(profile)))
	_ = binary.Write(&data, binary.LittleEndian, uint32(26))
	_ = binary.Write(&data, binary.LittleEndian, uint32(0))
	data.Write(profile)

	path := writeTestImage(t, "profile.tif", data.Bytes())
	got, err := ExtractEmbeddedProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, profile) {
		t.Fatal("extracted TIFF profile does not match the embedded profile")
	}
}

func TestExtractEmbeddedProfileNotPresent(t *testing.T) {
	tests := map[string][]byte{
		"plain.jpg": {0xff, 0xd8, 0xff, 0xd9},
		"plain.png": pngWithoutProfile(t),
		"plain.tif": {'I', 'I', 42, 0, 8, 0, 0, 0, 0, 0},
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ExtractEmbeddedProfile(writeTestImage(t, name, data))
			if !errors.Is(err, ErrNoEmbeddedProfile) {
				t.Fatalf("ExtractEmbeddedProfile() error = %v; want ErrNoEmbeddedProfile", err)
			}
		})
	}
}

func TestExtractPNGProfileRejectsBadChecksum(t *testing.T) {
	var data bytes.Buffer
	data.WriteString("\x89PNG\r\n\x1a\n")
	writePNGChunk(t, &data, "iCCP", []byte("name\x00\x00invalid"))
	encoded := data.Bytes()
	encoded[len(encoded)-1] ^= 0xff
	_, err := ExtractEmbeddedProfile(writeTestImage(t, "bad.png", encoded))
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("checksum")) {
		t.Fatalf("ExtractEmbeddedProfile() error = %v; want checksum error", err)
	}
}

func TestNormalizeEmbeddedToSRGBWithoutProfile(t *testing.T) {
	input := writeTestImage(t, "plain.png", pngWithoutProfile(t))
	err := NormalizeEmbeddedToSRGB(context.Background(), input, filepath.Join(t.TempDir(), "output.tif"))
	if !errors.Is(err, ErrNoEmbeddedProfile) {
		t.Fatalf("NormalizeEmbeddedToSRGB() error = %v; want ErrNoEmbeddedProfile", err)
	}
}

func TestExtractEmbeddedProfileRejectsUnsupportedFormat(t *testing.T) {
	_, err := ExtractEmbeddedProfile(writeTestImage(t, "image.webp", []byte("RIFF-not-an-image")))
	if err == nil || errors.Is(err, ErrNoEmbeddedProfile) {
		t.Fatalf("ExtractEmbeddedProfile() error = %v; want unsupported format", err)
	}
}

func testICCProfile(size int) []byte {
	profile := make([]byte, size)
	binary.BigEndian.PutUint32(profile[0:4], uint32(size))
	copy(profile[36:40], "acsp")
	for i := 128; i < len(profile); i++ {
		profile[i] = byte(i)
	}
	return profile
}

func writeJPEGICCChunk(t *testing.T, dst *bytes.Buffer, payload []byte, sequence, total byte) {
	t.Helper()
	dst.Write([]byte{0xff, 0xe2})
	_ = binary.Write(dst, binary.BigEndian, uint16(2+14+len(payload)))
	dst.WriteString("ICC_PROFILE\x00")
	dst.WriteByte(sequence)
	dst.WriteByte(total)
	dst.Write(payload)
}

func writePNGChunk(t *testing.T, dst *bytes.Buffer, chunkType string, payload []byte) {
	t.Helper()
	_ = binary.Write(dst, binary.BigEndian, uint32(len(payload)))
	dst.WriteString(chunkType)
	dst.Write(payload)
	checksum := crc32.NewIEEE()
	_, _ = checksum.Write([]byte(chunkType))
	_, _ = checksum.Write(payload)
	_ = binary.Write(dst, binary.BigEndian, checksum.Sum32())
}

func pngWithoutProfile(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	data.WriteString("\x89PNG\r\n\x1a\n")
	writePNGChunk(t, &data, "IEND", nil)
	return data.Bytes()
}

func writeTestImage(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
