// Package icc provides an optional LittleCMS adapter for RGB-to-CMYK TIFF conversion.
package icc

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Intent int

const (
	Perceptual Intent = iota
	RelativeColorimetric
	Saturation
	AbsoluteColorimetric
)

// Converter runs LittleCMS's tificc utility. Keeping this adapter separate lets
// the image pipeline remain pure Go while using the printer vendor's ICC profile.
type Converter struct {
	Executable             string
	InputProfile           string
	OutputProfile          string
	Intent                 Intent
	BlackPointCompensation bool
	EmbedOutputProfile     bool
	HandleAlpha            bool
	OutputDepth            int
	InkLimit               int
}

func DefaultConverter(outputProfile string) Converter {
	return Converter{
		Executable: "tificc", InputProfile: "*sRGB", OutputProfile: outputProfile,
		Intent: Perceptual, BlackPointCompensation: true, EmbedOutputProfile: true,
		HandleAlpha: true, OutputDepth: 16,
	}
}

// DefaultToSRGBConverter returns a 16-bit converter for normalizing an RGB TIFF
// with a known source profile into embedded-profile sRGB.
func DefaultToSRGBConverter(inputProfile string) Converter {
	c := DefaultConverter("*sRGB")
	c.InputProfile = inputProfile
	return c
}

func (c Converter) Convert(ctx context.Context, inputTIFF, outputTIFF string) error {
	if c.OutputProfile == "" {
		return fmt.Errorf("icc: output printer profile is required")
	}
	if !isTIFF(inputTIFF) || !isTIFF(outputTIFF) {
		return fmt.Errorf("icc: tificc input and output must use a .tif or .tiff extension")
	}
	if c.Intent < Perceptual || c.Intent > AbsoluteColorimetric {
		return fmt.Errorf("icc: unsupported rendering intent %d", c.Intent)
	}
	if c.OutputDepth != 0 && c.OutputDepth != 8 && c.OutputDepth != 16 && c.OutputDepth != 32 {
		return fmt.Errorf("icc: output depth must be 8, 16, or 32 bits")
	}
	if c.InkLimit < 0 || c.InkLimit > 400 {
		return fmt.Errorf("icc: ink limit must be in [0, 400]")
	}
	executable := c.Executable
	if executable == "" {
		executable = "tificc"
	}
	if _, err := exec.LookPath(executable); err != nil {
		return fmt.Errorf("icc: find %s: %w", executable, err)
	}
	inputProfile := c.InputProfile
	if inputProfile == "" {
		inputProfile = "*sRGB"
	}
	args := []string{"-i" + inputProfile, "-o" + c.OutputProfile, fmt.Sprintf("-t%d", c.Intent)}
	if c.BlackPointCompensation {
		args = append(args, "-b")
	}
	if c.EmbedOutputProfile {
		args = append(args, "-e")
	}
	if c.HandleAlpha {
		args = append(args, "-a")
	}
	if c.OutputDepth != 0 {
		args = append(args, fmt.Sprintf("-w%d", c.OutputDepth))
	}
	if c.InkLimit > 0 {
		args = append(args, fmt.Sprintf("-k%d", c.InkLimit))
	}

	dir := filepath.Dir(outputTIFF)
	tmp, err := os.CreateTemp(dir, ".autocolor-icc-*.tif")
	if err != nil {
		return fmt.Errorf("icc: create temporary output: %w", err)
	}
	tmpName := tmp.Name()
	if err = tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("icc: close temporary output: %w", err)
	}
	_ = os.Remove(tmpName)
	defer os.Remove(tmpName)

	args = append(args, inputTIFF, tmpName)
	cmd := exec.CommandContext(ctx, executable, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("icc: conversion canceled: %w", ctxErr)
		}
		return fmt.Errorf("icc: tificc failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if err = validateTIFFStructure(tmpName); err != nil {
		message := strings.TrimSpace(string(output))
		if message != "" {
			return fmt.Errorf("icc: invalid tificc output: %w: %s", err, message)
		}
		return fmt.Errorf("icc: invalid tificc output: %w", err)
	}
	if err = os.Rename(tmpName, outputTIFF); err != nil {
		return fmt.Errorf("icc: replace output: %w", err)
	}
	return nil
}

func validateTIFFStructure(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var header [8]byte
	if _, err = io.ReadFull(f, header[:]); err != nil {
		return fmt.Errorf("read TIFF header: %w", err)
	}
	var order binary.ByteOrder
	switch string(header[0:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return fmt.Errorf("invalid TIFF byte order")
	}
	if order.Uint16(header[2:4]) != 42 {
		return fmt.Errorf("unsupported TIFF header")
	}
	if _, err = f.Seek(int64(order.Uint32(header[4:8])), io.SeekStart); err != nil {
		return fmt.Errorf("seek TIFF directory: %w", err)
	}
	var countBytes [2]byte
	if _, err = io.ReadFull(f, countBytes[:]); err != nil {
		return fmt.Errorf("read TIFF directory: %w", err)
	}
	entryCount := int(order.Uint16(countBytes[:]))
	if entryCount == 0 || entryCount > 4096 {
		return fmt.Errorf("invalid TIFF directory entry count %d", entryCount)
	}
	var hasWidth, hasHeight, hasStripOffsets, hasStripCounts, hasTileOffsets, hasTileCounts bool
	var entry [12]byte
	for range entryCount {
		if _, err = io.ReadFull(f, entry[:]); err != nil {
			return fmt.Errorf("read TIFF directory entry: %w", err)
		}
		switch order.Uint16(entry[0:2]) {
		case 256:
			hasWidth = true
		case 257:
			hasHeight = true
		case 273:
			hasStripOffsets = true
		case 279:
			hasStripCounts = true
		case 324:
			hasTileOffsets = true
		case 325:
			hasTileCounts = true
		}
	}
	if !hasWidth || !hasHeight {
		return fmt.Errorf("TIFF dimensions are missing")
	}
	if !(hasStripOffsets && hasStripCounts) && !(hasTileOffsets && hasTileCounts) {
		return fmt.Errorf("TIFF pixel offsets or byte counts are missing")
	}
	return nil
}

func isTIFF(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".tif" || ext == ".tiff"
}
