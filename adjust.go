package autocolor

import (
	"context"
	"math"
)

func (img *linearImage) whiteBalance(ctx context.Context, cfg WhiteBalanceConfig) (float64, float64, float64, error) {
	low, high, count, err := img.luminanceRange(ctx, cfg.LowPercentile, cfg.HighPercentile)
	if err != nil || count == 0 {
		return 1, 1, 1, err
	}
	var rsum, gsum, bsum float64
	var selected int
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return 1, 1, 1, err
		}
		for x := 0; x < img.w; x++ {
			p := img.pix[y*img.w+x]
			lum := luminance(p)
			if p.a > 0.01 && lum >= low && lum <= high {
				rsum += p.r
				gsum += p.g
				bsum += p.b
				selected++
			}
		}
	}
	if selected == 0 || rsum <= 1e-12 || gsum <= 1e-12 || bsum <= 1e-12 {
		return 1, 1, 1, nil
	}
	rGain := clamp(gsum/rsum, cfg.MinGain, cfg.MaxGain)
	bGain := clamp(gsum/bsum, cfg.MinGain, cfg.MaxGain)
	for i := range img.pix {
		img.pix[i].r = clamp01(img.pix[i].r * rGain)
		img.pix[i].b = clamp01(img.pix[i].b * bGain)
	}
	return rGain, 1, bGain, nil
}

func (img *linearImage) autoExposure(ctx context.Context, cfg ExposureConfig) (float64, float64, error) {
	black, white, count, err := img.luminanceRange(ctx, cfg.BlackPercentile, cfg.WhitePercentile)
	if err != nil || count == 0 {
		return 0, 1, err
	}
	if white-black < cfg.MinRange {
		mid := (black + white) / 2
		black = clamp01(mid - cfg.MinRange/2)
		white = clamp01(black + cfg.MinRange)
		black = clamp01(white - cfg.MinRange)
	}
	denom := white - black
	if denom <= 1e-12 {
		return black, white, nil
	}
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return black, white, err
		}
		for x := 0; x < img.w; x++ {
			p := &img.pix[y*img.w+x]
			target := clamp01((luminance(*p) - black) / denom)
			applyLuminance(p, target)
		}
	}
	return black, white, nil
}

func (img *linearImage) toneCurve(ctx context.Context, strength float64) error {
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		for x := 0; x < img.w; x++ {
			p := &img.pix[y*img.w+x]
			v := clamp01(luminance(*p))
			sCurve := v * v * (3 - 2*v)
			applyLuminance(p, v+(sCurve-v)*strength)
		}
	}
	return nil
}

func (img *linearImage) adjustSaturation(ctx context.Context, cfg SaturationConfig) error {
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		for x := 0; x < img.w; x++ {
			p := &img.pix[y*img.w+x]
			yv := clamp01(luminance(*p))
			shadowWeight := clamp01((0.35 - yv) / 0.35)
			highlightWeight := clamp01((yv - 0.70) / 0.30)
			gain := cfg.Gain * (1 + cfg.ShadowBoost*shadowWeight - cfg.HighlightReduction*highlightWeight)
			l, a, b := linearRGBToLab(p.r, p.g, p.b)
			r, g, blue := labToLinearRGB(l, a*gain, b*gain)
			p.r, p.g, p.b = clamp01(r), clamp01(g), clamp01(blue)
		}
	}
	return nil
}

func (img *linearImage) luminanceRange(ctx context.Context, lowP, highP float64) (float64, float64, int, error) {
	var hist [histogramBins]int
	count := 0
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return 0, 0, 0, err
		}
		for x := 0; x < img.w; x++ {
			p := img.pix[y*img.w+x]
			if p.a <= 0.01 {
				continue
			}
			bin := int(math.Round(clamp01(luminance(p)) * (histogramBins - 1)))
			hist[bin]++
			count++
		}
	}
	if count == 0 {
		return 0, 1, 0, nil
	}
	return histogramQuantile(hist[:], count, lowP), histogramQuantile(hist[:], count, highP), count, nil
}

func histogramQuantile(hist []int, count int, q float64) float64 {
	target := int(math.Round(q * float64(count-1)))
	seen := 0
	for i, n := range hist {
		seen += n
		if seen > target {
			return float64(i) / float64(len(hist)-1)
		}
	}
	return 1
}
