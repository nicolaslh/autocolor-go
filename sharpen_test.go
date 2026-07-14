package autocolor

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"
)

func TestRowBufferedSharpenMatchesFullImageReference(t *testing.T) {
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
				if !reflect.DeepEqual(actual.pix, expected.pix) {
					for i := range actual.pix {
						if actual.pix[i] != expected.pix[i] {
							t.Fatalf("pixel %d = %+v; full-buffer reference = %+v", i, actual.pix[i], expected.pix[i])
						}
					}
					t.Fatal("row-buffered result differs from full-buffer reference")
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
		img.blurLuminanceRow(y, horizontal[y*img.w:(y+1)*img.w], kernel, radius)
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
