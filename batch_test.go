package autocolor

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestProcessBatchKeepsInputOrder(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.png")
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 15), G: uint8(y * 15), B: 80, A: 255})
		}
	}
	if err = Encode(f, img, DefaultEncodeOptions(FormatPNG)); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	jobs := []FileJob{
		{InputPath: input, OutputPath: filepath.Join(dir, "a.jpg"), Options: DefaultEncodeOptions(FormatJPEG)},
		{InputPath: filepath.Join(dir, "missing.png"), OutputPath: filepath.Join(dir, "b.jpg"), Options: DefaultEncodeOptions(FormatJPEG)},
		{InputPath: input, OutputPath: filepath.Join(dir, "c.tif"), Options: DefaultEncodeOptions(FormatTIFF)},
	}
	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	results := p.ProcessBatch(context.Background(), jobs, 2)
	if len(results) != len(jobs) {
		t.Fatalf("len(results) = %d; want %d", len(results), len(jobs))
	}
	for i := range jobs {
		if results[i].Job.OutputPath != jobs[i].OutputPath {
			t.Fatalf("result %d is out of order", i)
		}
	}
	if results[0].Err != nil || results[2].Err != nil {
		t.Fatalf("successful jobs returned errors: %v, %v", results[0].Err, results[2].Err)
	}
	if results[1].Err == nil {
		t.Fatal("missing input job did not return an error")
	}
}
