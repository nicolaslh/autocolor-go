package autocolor

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"reflect"
	"testing"
)

func TestDefaultConfigValid(t *testing.T) {
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatalf("DefaultConfig.Validate() = %v", err)
	}
}

func TestAutoColorDeterministicAndPreservesAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(5, 7, 37, 31))
	for y := src.Bounds().Min.Y; y < src.Bounds().Max.Y; y++ {
		for x := src.Bounds().Min.X; x < src.Bounds().Max.X; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x*7 + y*3) % 256), G: uint8((x*2 + y*11) % 256), B: uint8((x*13 + y) % 256),
				A: uint8(100 + (x+y)%156),
			})
		}
	}
	first, err := AutoColor(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	second, err := AutoColor(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Pix, second.Pix) {
		t.Fatal("processing is not deterministic")
	}
	if first.Bounds() != image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()) {
		t.Fatalf("unexpected bounds: %v", first.Bounds())
	}
	for y := 0; y < first.Bounds().Dy(); y++ {
		for x := 0; x < first.Bounds().Dx(); x++ {
			got := first.NRGBAAt(x, y).A
			want := src.NRGBAAt(x+src.Bounds().Min.X, y+src.Bounds().Min.Y).A
			if got != want {
				t.Fatalf("alpha at %d,%d = %d; want %d", x, y, got, want)
			}
		}
	}
}

func TestWhiteBalanceCorrectsWarmCast(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			v := uint8(40 + (x+y)*120/126)
			src.SetNRGBA(x, y, color.NRGBA{R: min(255, v+60), G: v, B: v / 2, A: 255})
		}
	}
	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	_, report, err := p.ProcessWithReport(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if report.RedGain >= 1 {
		t.Fatalf("red gain = %.3f; want < 1", report.RedGain)
	}
	if report.BlueGain <= 1 {
		t.Fatalf("blue gain = %.3f; want > 1", report.BlueGain)
	}
}

func TestCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := AutoColor(ctx, image.NewNRGBA(image.Rect(0, 0, 10, 10)))
	if err == nil {
		t.Fatal("AutoColor() succeeded with canceled context")
	}
}

func TestEncodeDecodeFormats(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for _, format := range []Format{FormatJPEG, FormatPNG, FormatTIFF} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := Encode(&buf, img, DefaultEncodeOptions(format)); err != nil {
				t.Fatal(err)
			}
			decoded, _, err := Decode(&buf)
			if err != nil {
				t.Fatal(err)
			}
			if decoded.Bounds() != img.Bounds() {
				t.Fatalf("bounds = %v; want %v", decoded.Bounds(), img.Bounds())
			}
		})
	}
}
