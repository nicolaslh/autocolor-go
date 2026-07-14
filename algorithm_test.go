package autocolor

import (
	"context"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/draw"
	"golang.org/x/image/tiff"
)

func TestProcess16PreservesAdjacentCodes(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(0, 0, 4, 1))
	values := []uint16{1, 2, 32768, 32769}
	for x, value := range values {
		src.SetNRGBA64(x, 0, color.NRGBA64{R: value, G: value, B: value, A: 65535})
	}
	p, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	dst, err := p.Process16(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range values {
		got := dst.NRGBA64At(x, 0).R
		if difference16(got, want) > 1 {
			t.Fatalf("code %d became %d", want, got)
		}
		if x > 0 && dst.NRGBA64At(x-1, 0).R == got {
			t.Fatalf("adjacent input codes collapsed at %d", want)
		}
	}
}

func TestToneCurveUsesPerceptualMidpoint(t *testing.T) {
	midY := float32(labInvF((50.0 + 16) / 116))
	img := &linearImage{w: 1, h: 1, pix: []pixel{{r: midY, g: midY, b: midY, a: 1}}}
	if err := img.toneCurve(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if delta := math.Abs(float64(luminance(img.pix[0]) - midY)); delta > 1e-5 {
		t.Fatalf("perceptual midpoint moved by %g", delta)
	}
}

func TestLabRoundTrip(t *testing.T) {
	colors := [][3]float64{{0, 0, 0}, {1, 1, 1}, {0.18, 0.18, 0.18}, {0.9, 0.1, 0.03}, {0.02, 0.5, 0.8}}
	for _, sample := range colors {
		l, a, b := linearRGBToLab(sample[0], sample[1], sample[2])
		r, g, blue := labToLinearRGB(l, a, b)
		if math.Abs(r-sample[0]) > 2e-7 || math.Abs(g-sample[1]) > 2e-7 || math.Abs(blue-sample[2]) > 2e-7 {
			t.Fatalf("LAB round trip for %v = [%g %g %g]", sample, r, g, blue)
		}
	}
}

func TestApplyLuminanceCompressesChromaWithoutClipping(t *testing.T) {
	p := pixel{r: 0.8, g: 0.02, b: 0.01, a: 1}
	applyLuminance(&p, 0.8)
	if p.r < 0 || p.r > 1 || p.g < 0 || p.g > 1 || p.b < 0 || p.b > 1 {
		t.Fatalf("pixel is out of gamut: %+v", p)
	}
	if delta := math.Abs(float64(luminance(p) - 0.8)); delta > 1e-5 {
		t.Fatalf("luminance = %f; want 0.8", luminance(p))
	}
}

func TestWhiteBalanceSkipsFullySaturatedScene(t *testing.T) {
	img := &linearImage{w: 32, h: 32, pix: make([]pixel, 32*32)}
	for i := range img.pix {
		img.pix[i] = pixel{r: 0.8, a: 1}
	}
	cfg := DefaultConfig().WhiteBalance
	r, g, b, confidence, err := img.whiteBalance(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if r != 1 || g != 1 || b != 1 {
		t.Fatalf("gains = %.3f/%.3f/%.3f; want no correction", r, g, b)
	}
	if confidence != 0 {
		t.Fatalf("confidence = %f; want 0", confidence)
	}
}

func TestExposureKeepsConfiguredOutputHeadroom(t *testing.T) {
	img := &linearImage{w: 101, h: 1, pix: make([]pixel, 101)}
	for i := range img.pix {
		value := float32(i) / 100
		img.pix[i] = pixel{r: value, g: value, b: value, a: 1}
	}
	cfg := DefaultConfig().Exposure
	cfg.BlackPercentile = 0
	cfg.WhitePercentile = 1
	if _, _, err := img.autoExposure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if delta := math.Abs(float64(luminance(img.pix[0])) - cfg.OutputBlack); delta > 1e-6 {
		t.Fatalf("black output = %f; want %f", luminance(img.pix[0]), cfg.OutputBlack)
	}
	if delta := math.Abs(float64(luminance(img.pix[100])) - cfg.OutputWhite); delta > 1e-6 {
		t.Fatalf("white output = %f; want %f", luminance(img.pix[100]), cfg.OutputWhite)
	}
}

func TestCLAHESmallImageHasNoEmptyTileArtifact(t *testing.T) {
	img := &linearImage{w: 10, h: 10, pix: make([]pixel, 100)}
	for i := range img.pix {
		img.pix[i] = pixel{r: 0.25, g: 0.25, b: 0.25, a: 1}
	}
	cfg := DefaultConfig().CLAHE
	cfg.Enabled = true
	if err := img.clahe(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	for i, p := range img.pix {
		if math.IsNaN(float64(p.r)) || p.r < 0 || p.r > 1 {
			t.Fatalf("pixel %d is invalid: %+v", i, p)
		}
	}
}

func TestProcessFileDefaultsTo16BitTIFF(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.png")
	output := filepath.Join(dir, "output.tif")
	src := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	src.SetNRGBA64(0, 0, color.NRGBA64{R: 32768, G: 16384, B: 8192, A: 65535})
	src.SetNRGBA64(1, 0, color.NRGBA64{R: 32769, G: 16385, B: 8193, A: 65535})
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	if err = Encode(f, src, EncodeOptions{Format: FormatPNG, BitDepth: 16}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ProcessFile(context.Background(), input, output, DefaultEncodeOptions(FormatTIFF)); err != nil {
		t.Fatal(err)
	}
	out, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := Decode(out)
	_ = out.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded.(*image.RGBA64); !ok {
		t.Fatalf("decoded output type = %T; want 16-bit RGB decoded as *image.RGBA64", decoded)
	}
}

func BenchmarkProcess1080p(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	p, err := New(DefaultConfig())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := p.Process(context.Background(), src); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProcessRealPhoto1080p(b *testing.B) {
	src := benchmarkRealPhoto1080p(b)
	p, err := New(DefaultConfig())
	if err != nil {
		b.Fatal(err)
	}
	b.Run("8-bit", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := p.Process(context.Background(), src); err != nil {
				b.Fatal(err)
			}
		}
	})
	src16 := imageToNRGBA64(src)
	b.Run("16-bit", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := p.Process16(context.Background(), src16); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkProcessFileRealPhotoTIFF1080p(b *testing.B) {
	src := benchmarkRealPhoto1080p(b)
	dir := b.TempDir()
	input := filepath.Join(dir, "real-photo.png")
	f, err := os.Create(input)
	if err != nil {
		b.Fatal(err)
	}
	if err = Encode(f, src, DefaultEncodeOptions(FormatPNG)); err != nil {
		_ = f.Close()
		b.Fatal(err)
	}
	if err = f.Close(); err != nil {
		b.Fatal(err)
	}
	p, err := New(DefaultConfig())
	if err != nil {
		b.Fatal(err)
	}
	for _, compression := range []struct {
		name  string
		value tiff.CompressionType
	}{
		{"uncompressed", tiff.Uncompressed},
		{"deflate", tiff.Deflate},
	} {
		b.Run(compression.name, func(b *testing.B) {
			output := filepath.Join(dir, compression.name+".tif")
			options := DefaultEncodeOptions(FormatTIFF)
			options.TIFFCompression = compression.value
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := p.ProcessFile(context.Background(), input, output, options); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func benchmarkRealPhoto1080p(b testing.TB) *image.NRGBA {
	b.Helper()
	f, err := os.Open(filepath.Join("testdata", "real-photo.png"))
	if err != nil {
		b.Fatal(err)
	}
	src, _, decodeErr := Decode(f)
	closeErr := f.Close()
	if decodeErr != nil {
		b.Fatal(decodeErr)
	}
	if closeErr != nil {
		b.Fatal(closeErr)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	sourceBounds := src.Bounds()
	cropHeight := sourceBounds.Dx() * 9 / 16
	cropTop := sourceBounds.Min.Y + (sourceBounds.Dy()-cropHeight)/2
	crop := image.Rect(sourceBounds.Min.X, cropTop, sourceBounds.Max.X, cropTop+cropHeight)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	return dst
}

func difference16(a, b uint16) uint16 {
	if a > b {
		return a - b
	}
	return b - a
}
