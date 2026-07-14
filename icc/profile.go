package icc

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
)

const maxICCProfileSize = 64 << 20

// ErrNoEmbeddedProfile indicates that an otherwise valid image has no embedded ICC profile.
var ErrNoEmbeddedProfile = errors.New("icc: no embedded profile")

// ExtractEmbeddedProfile reads an ICC profile from JPEG APP2, PNG iCCP, or
// classic TIFF tag 34675 metadata.
func ExtractEmbeddedProfile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("icc: open image metadata: %w", err)
	}
	defer f.Close()
	var signature [8]byte
	n, err := io.ReadFull(f, signature[:])
	if err != nil && err != io.ErrUnexpectedEOF {
		return nil, fmt.Errorf("icc: read image signature: %w", err)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	switch {
	case n >= 2 && signature[0] == 0xff && signature[1] == 0xd8:
		return extractJPEGProfile(f)
	case n == 8 && bytes.Equal(signature[:], []byte("\x89PNG\r\n\x1a\n")):
		return extractPNGProfile(f)
	case n >= 4 && (bytes.Equal(signature[:4], []byte{'I', 'I', 42, 0}) || bytes.Equal(signature[:4], []byte{'M', 'M', 0, 42})):
		return extractTIFFProfile(f)
	default:
		return nil, fmt.Errorf("icc: unsupported image format")
	}
}

func extractJPEGProfile(r io.ReadSeeker) ([]byte, error) {
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi != [2]byte{0xff, 0xd8} {
		return nil, fmt.Errorf("icc: invalid JPEG header")
	}
	chunks := map[int][]byte{}
	totalChunks := 0
	for {
		marker, err := nextJPEGMarker(r)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("icc: read JPEG marker: %w", err)
		}
		if marker == 0xd9 || marker == 0xda {
			break
		}
		if marker == 0x01 || marker >= 0xd0 && marker <= 0xd7 {
			continue
		}
		var lengthBytes [2]byte
		if _, err = io.ReadFull(r, lengthBytes[:]); err != nil {
			return nil, fmt.Errorf("icc: read JPEG segment length: %w", err)
		}
		segmentLength := int(binary.BigEndian.Uint16(lengthBytes[:]))
		if segmentLength < 2 {
			return nil, fmt.Errorf("icc: invalid JPEG segment length")
		}
		payloadLength := segmentLength - 2
		if marker != 0xe2 {
			if _, err = r.Seek(int64(payloadLength), io.SeekCurrent); err != nil {
				return nil, err
			}
			continue
		}
		payload := make([]byte, payloadLength)
		if _, err = io.ReadFull(r, payload); err != nil {
			return nil, fmt.Errorf("icc: read JPEG APP2 segment: %w", err)
		}
		if len(payload) < 14 || !bytes.Equal(payload[:12], []byte("ICC_PROFILE\x00")) {
			continue
		}
		sequence, total := int(payload[12]), int(payload[13])
		if sequence < 1 || total < 1 || sequence > total {
			return nil, fmt.Errorf("icc: invalid JPEG ICC chunk numbering")
		}
		if totalChunks != 0 && totalChunks != total {
			return nil, fmt.Errorf("icc: inconsistent JPEG ICC chunk count")
		}
		if _, exists := chunks[sequence]; exists {
			return nil, fmt.Errorf("icc: duplicate JPEG ICC chunk %d", sequence)
		}
		totalChunks = total
		chunks[sequence] = append([]byte(nil), payload[14:]...)
	}
	if totalChunks == 0 {
		return nil, ErrNoEmbeddedProfile
	}
	var profile []byte
	for i := 1; i <= totalChunks; i++ {
		chunk, ok := chunks[i]
		if !ok {
			return nil, fmt.Errorf("icc: missing JPEG ICC chunk %d", i)
		}
		if len(profile)+len(chunk) > maxICCProfileSize {
			return nil, fmt.Errorf("icc: embedded profile exceeds %d bytes", maxICCProfileSize)
		}
		profile = append(profile, chunk...)
	}
	return validateProfile(profile)
}

func nextJPEGMarker(r io.Reader) (byte, error) {
	var b [1]byte
	for {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, err
		}
		if b[0] != 0xff {
			continue
		}
		for {
			if _, err := io.ReadFull(r, b[:]); err != nil {
				return 0, err
			}
			if b[0] != 0xff {
				break
			}
		}
		if b[0] != 0x00 {
			return b[0], nil
		}
	}
}

func extractPNGProfile(r io.ReadSeeker) ([]byte, error) {
	var signature [8]byte
	if _, err := io.ReadFull(r, signature[:]); err != nil || !bytes.Equal(signature[:], []byte("\x89PNG\r\n\x1a\n")) {
		return nil, fmt.Errorf("icc: invalid PNG header")
	}
	for {
		var header [8]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return nil, fmt.Errorf("icc: read PNG chunk: %w", err)
		}
		length := binary.BigEndian.Uint32(header[0:4])
		chunkType := header[4:8]
		if string(chunkType) == "IEND" {
			return nil, ErrNoEmbeddedProfile
		}
		if string(chunkType) != "iCCP" {
			if _, err := r.Seek(int64(length)+4, io.SeekCurrent); err != nil {
				return nil, err
			}
			continue
		}
		if length > maxICCProfileSize {
			return nil, fmt.Errorf("icc: PNG iCCP chunk exceeds %d bytes", maxICCProfileSize)
		}
		data := make([]byte, int(length))
		if _, err := io.ReadFull(r, data); err != nil {
			return nil, fmt.Errorf("icc: read PNG iCCP data: %w", err)
		}
		var checksumBytes [4]byte
		if _, err := io.ReadFull(r, checksumBytes[:]); err != nil {
			return nil, fmt.Errorf("icc: read PNG iCCP checksum: %w", err)
		}
		checksumInput := append(append(make([]byte, 0, 4+len(data)), chunkType...), data...)
		if crc32.ChecksumIEEE(checksumInput) != binary.BigEndian.Uint32(checksumBytes[:]) {
			return nil, fmt.Errorf("icc: invalid PNG iCCP checksum")
		}
		nameEnd := bytes.IndexByte(data, 0)
		if nameEnd < 1 || nameEnd > 79 || nameEnd+2 > len(data) || data[nameEnd+1] != 0 {
			return nil, fmt.Errorf("icc: invalid PNG iCCP header")
		}
		zr, err := zlib.NewReader(bytes.NewReader(data[nameEnd+2:]))
		if err != nil {
			return nil, fmt.Errorf("icc: decompress PNG profile: %w", err)
		}
		profile, readErr := io.ReadAll(io.LimitReader(zr, maxICCProfileSize+1))
		closeErr := zr.Close()
		if readErr != nil {
			return nil, fmt.Errorf("icc: decompress PNG profile: %w", readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("icc: close PNG profile stream: %w", closeErr)
		}
		if len(profile) > maxICCProfileSize {
			return nil, fmt.Errorf("icc: embedded profile exceeds %d bytes", maxICCProfileSize)
		}
		return validateProfile(profile)
	}
}

func extractTIFFProfile(f *os.File) ([]byte, error) {
	var header [8]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return nil, fmt.Errorf("icc: read TIFF header: %w", err)
	}
	var order binary.ByteOrder
	if string(header[0:2]) == "II" {
		order = binary.LittleEndian
	} else if string(header[0:2]) == "MM" {
		order = binary.BigEndian
	} else {
		return nil, fmt.Errorf("icc: invalid TIFF byte order")
	}
	if order.Uint16(header[2:4]) != 42 {
		return nil, fmt.Errorf("icc: unsupported TIFF header")
	}
	if _, err := f.Seek(int64(order.Uint32(header[4:8])), io.SeekStart); err != nil {
		return nil, err
	}
	var countBytes [2]byte
	if _, err := io.ReadFull(f, countBytes[:]); err != nil {
		return nil, fmt.Errorf("icc: read TIFF directory: %w", err)
	}
	entryCount := int(order.Uint16(countBytes[:]))
	var entry [12]byte
	for range entryCount {
		if _, err := io.ReadFull(f, entry[:]); err != nil {
			return nil, fmt.Errorf("icc: read TIFF directory entry: %w", err)
		}
		if order.Uint16(entry[0:2]) != 34675 {
			continue
		}
		typeID := order.Uint16(entry[2:4])
		if typeID != 1 && typeID != 7 {
			return nil, fmt.Errorf("icc: invalid TIFF ICC tag type %d", typeID)
		}
		length := order.Uint32(entry[4:8])
		if length < 128 || length > maxICCProfileSize {
			return nil, fmt.Errorf("icc: invalid TIFF ICC profile size %d", length)
		}
		profile := make([]byte, int(length))
		if length <= 4 {
			copy(profile, entry[8:8+length])
		} else if _, err := f.ReadAt(profile, int64(order.Uint32(entry[8:12]))); err != nil {
			return nil, fmt.Errorf("icc: read TIFF ICC profile: %w", err)
		}
		return validateProfile(profile)
	}
	return nil, ErrNoEmbeddedProfile
}

func validateProfile(profile []byte) ([]byte, error) {
	if len(profile) < 128 || !bytes.Equal(profile[36:40], []byte("acsp")) {
		return nil, fmt.Errorf("icc: invalid embedded profile header")
	}
	declaredSize := int(binary.BigEndian.Uint32(profile[0:4]))
	if declaredSize < 128 || declaredSize > len(profile) || declaredSize > maxICCProfileSize {
		return nil, fmt.Errorf("icc: invalid embedded profile size %d", declaredSize)
	}
	return append([]byte(nil), profile[:declaredSize]...), nil
}
