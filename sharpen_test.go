package autocolor

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"testing"
)

func TestRowBufferedSharpenMatchesFullImageReferenceAt16Bit(t *testing.T) {
	for _, size := range [][2]int{{1, 1}, {3, 2}, {13, 9}} {
		for _, sigma := range []float64{0.4, 0.8, 2.5} {
			name := fmtSharpenCase(size[0], size[1], sigma)
			t.Run(name, func(t *testing.T) {
				actual := patternedLinearImage(size[0], size[1])
				expected := cloneLinearImage(actual)
				cfg := SharpenConfig{Enabled: true, Radius: sigma, Amount: 0.7, Threshold: 0.004}
				sharpenFullImageReference(expected, cfg)
				if err := actual.sharpen(context.Background(), cfg); err != nil {
					t.Fatal(err)
				}
				for i := range actual.pix {
					got, want := actual.pix[i], expected.pix[i]
					maxDelta := max(
						math.Abs(float64(got.r-want.r)),
						math.Abs(float64(got.g-want.g)),
						math.Abs(float64(got.b-want.b)),
					)
					if maxDelta > 1e-6 || got.a != want.a {
						t.Fatalf("pixel %d = %+v; full-buffer reference = %+v", i, got, want)
					}
				}
				actual16, err := actual.nrgba64(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				expected16, err := expected.nrgba64(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(actual16.Pix, expected16.Pix) {
					t.Fatal("row-luminance cache changed final 16-bit output codes")
				}
			})
		}
	}
}

func sharpenFullImageReference(img *linearImage, cfg SharpenConfig) {
	radius, kernel := gaussianKernel(cfg.Radius)
	horizontal := make([]float32, len(img.pix))
	blurred := make([]float32, len(img.pix))
	for y := 0; y < img.h; y++ {
		for x := 0; x < img.w; x++ {
			var value float32
			for k := -radius; k <= radius; k++ {
				src := img.pix[y*img.w+clampInt(x+k, 0, img.w-1)]
				value += luminance(src) * kernel[k+radius]
			}
			horizontal[y*img.w+x] = value
		}
	}
	for y := 0; y < img.h; y++ {
		for x := 0; x < img.w; x++ {
			for k := -radius; k <= radius; k++ {
				blurred[y*img.w+x] += horizontal[clampInt(y+k, 0, img.h-1)*img.w+x] * kernel[k+radius]
			}
		}
	}
	for i := range img.pix {
		originalY := luminance(img.pix[i])
		detail := originalY - blurred[i]
		if math.Abs(float64(detail)) >= cfg.Threshold {
			applyLuminance(&img.pix[i], originalY+float32(cfg.Amount)*detail)
		}
	}
}

func patternedLinearImage(width, height int) *linearImage {
	img := &linearImage{w: width, h: height, pix: make([]pixel, width*height)}
	for i := range img.pix {
		img.pix[i] = pixel{
			r: float32((i*17+3)%97) / 96,
			g: float32((i*31+7)%89) / 88,
			b: float32((i*13+11)%83) / 82,
			a: float32((i*5+19)%79) / 78,
		}
	}
	return img
}

func cloneLinearImage(src *linearImage) *linearImage {
	return &linearImage{w: src.w, h: src.h, pix: append([]pixel(nil), src.pix...)}
}

func fmtSharpenCase(width, height int, sigma float64) string {
	return fmt.Sprintf("%dx%d/sigma_%.1f", width, height, sigma)
}
