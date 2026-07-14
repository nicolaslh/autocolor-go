package autocolor

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"math"
	"runtime"
	"testing"
)

func TestKnownLuminanceOptimizationPreserves16BitOutput(t *testing.T) {
	tests := []struct {
		name      string
		optimized func(*linearImage) error
		legacy    func(*linearImage) error
	}{
		{
			name: "exposure",
			optimized: func(img *linearImage) error {
				_, _, err := img.autoExposure(context.Background(), DefaultConfig().Exposure)
				return err
			},
			legacy: func(img *linearImage) error {
				return legacyAutoExposure(img, DefaultConfig().Exposure)
			},
		},
		{
			name: "tone",
			optimized: func(img *linearImage) error {
				return img.toneCurve(context.Background(), DefaultConfig().Tone.Strength)
			},
			legacy: func(img *linearImage) error {
				legacyToneCurve(img, DefaultConfig().Tone.Strength)
				return nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			optimized := patternedLinearImage(31, 17)
			legacy := cloneLinearImage(optimized)
			if err := test.optimized(optimized); err != nil {
				t.Fatal(err)
			}
			if err := test.legacy(legacy); err != nil {
				t.Fatal(err)
			}
			optimized16, err := optimized.nrgba64(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			legacy16, err := legacy.nrgba64(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(optimized16.Pix, legacy16.Pix) {
				t.Fatal("optimized path changed final 16-bit output codes")
			}
		})
	}
}

func legacyAutoExposure(img *linearImage, cfg ExposureConfig) error {
	black, white, count, err := img.luminanceRange(context.Background(), cfg.BlackPercentile, cfg.WhitePercentile)
	if err != nil || count == 0 {
		return err
	}
	if white-black < cfg.MinRange {
		mid := (black + white) / 2
		black = clamp01(mid - cfg.MinRange/2)
		white = clamp01(black + cfg.MinRange)
		black = clamp01(white - cfg.MinRange)
	}
	denom := white - black
	if denom <= 1e-12 {
		return nil
	}
	for i := range img.pix {
		p := &img.pix[i]
		normalized := clamp01((float64(luminance(*p)) - black) / denom)
		target := cfg.OutputBlack + normalized*(cfg.OutputWhite-cfg.OutputBlack)
		applyLuminance(p, float32(target))
	}
	return nil
}

func legacyToneCurve(img *linearImage, strength float64) {
	for i := range img.pix {
		p := &img.pix[i]
		yv := clamp01(float64(luminance(*p)))
		perceptual := clamp01((116*labF(yv) - 16) / 100)
		sCurve := perceptual * perceptual * (3 - 2*perceptual)
		targetL := perceptual + (sCurve-perceptual)*strength
		targetY := labInvF((targetL*100 + 16) / 116)
		applyLuminance(p, float32(targetY))
	}
}

func TestApplyLuminanceFromMatchesLegacyQuantization(t *testing.T) {
	optimized := patternedLinearImage(257, 1)
	legacy := cloneLinearImage(optimized)
	for i := range optimized.pix {
		target := float32(math.Mod(float64(i)*0.037, 1))
		applyLuminanceFrom(&optimized.pix[i], luminance(optimized.pix[i]), target)
		applyLuminance(&legacy.pix[i], target)
	}
	optimized16, _ := optimized.nrgba64(context.Background())
	legacy16, _ := legacy.nrgba64(context.Background())
	if !bytes.Equal(optimized16.Pix, legacy16.Pix) {
		t.Fatal("known-luminance path changed final 16-bit output codes")
	}
}

func TestParallelStagesMatchSingleThreadOutput(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(0, 0, 600, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 600; x++ {
			src.SetNRGBA64(x, y, color.NRGBA64{
				R: uint16((x*97 + y*13) % 65536),
				G: uint16((x*31 + y*71) % 65536),
				B: uint16((x*53 + y*29) % 65536),
				A: uint16(16384 + (x*17+y*19)%49152),
			})
		}
	}
	processor, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}

	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	single, singleReport, err := processor.ProcessWithReport16(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	runtime.GOMAXPROCS(min(4, runtime.NumCPU()))
	parallel, parallelReport, err := processor.ProcessWithReport16(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(single.Pix, parallel.Pix) {
		t.Fatal("parallel processing changed output pixels")
	}
	if singleReport != parallelReport {
		t.Fatalf("parallel report = %+v; single-thread report = %+v", parallelReport, singleReport)
	}
}

func TestFusedGlobalAdjustmentsMatchSeparateStages(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(0, 0, 223, 157))
	for y := 0; y < src.Bounds().Dy(); y++ {
		for x := 0; x < src.Bounds().Dx(); x++ {
			src.SetNRGBA64(x, y, color.NRGBA64{
				R: uint16((x*211 + y*37) % 65536),
				G: uint16((x*67 + y*173) % 65536),
				B: uint16((x*139 + y*83) % 65536),
				A: uint16(8192 + (x*43+y*59)%57344),
			})
		}
	}
	cfg := DefaultConfig()
	processor, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fused, fusedReport, err := processor.ProcessWithReport16(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}

	separate, err := newLinearImage(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	separateReport := Report{RedGain: 1, GreenGain: 1, BlueGain: 1}
	separateReport.RedGain, separateReport.GreenGain, separateReport.BlueGain, separateReport.WhiteBalanceConfidence, err = separate.whiteBalance(context.Background(), cfg.WhiteBalance)
	if err != nil {
		t.Fatal(err)
	}
	separateReport.BlackPoint, separateReport.WhitePoint, err = separate.autoExposure(context.Background(), cfg.Exposure)
	if err != nil {
		t.Fatal(err)
	}
	if err = separate.toneCurve(context.Background(), cfg.Tone.Strength); err != nil {
		t.Fatal(err)
	}
	if err = separate.adjustSaturation(context.Background(), cfg.Saturation); err != nil {
		t.Fatal(err)
	}
	if err = separate.sharpen(context.Background(), cfg.Sharpen); err != nil {
		t.Fatal(err)
	}
	separate16, err := separate.nrgba64(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fused.Pix, separate16.Pix) {
		t.Fatal("fused global adjustments changed output pixels")
	}
	if fusedReport != separateReport {
		t.Fatalf("fused report = %+v; separate-stage report = %+v", fusedReport, separateReport)
	}
}
