package autocolor

import (
	"context"
	"math"
)

func (img *linearImage) whiteBalance(ctx context.Context, cfg WhiteBalanceConfig) (float64, float64, float64, float64, error) {
	low, high, count, err := img.luminanceRange(ctx, cfg.LowPercentile, cfg.HighPercentile)
	if err != nil || count == 0 {
		return 1, 1, 1, 0, err
	}
	var rsum, gsum, bsum, weightSum float64
	var selected int
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return 1, 1, 1, 0, err
		}
		for x := 0; x < img.w; x++ {
			p := img.pix[y*img.w+x]
			lum := float64(luminance(p))
			if p.a > 0.01 && lum >= low && lum <= high {
				maxChannel := max(p.r, p.g, p.b)
				var saturation float32
				if maxChannel > 1e-8 {
					saturation = (maxChannel - min(p.r, p.g, p.b)) / maxChannel
				}
				neutrality := 1 - clamp01f(saturation)
				weight := float64(p.a * neutrality * neutrality)
				rsum += float64(p.r) * weight
				gsum += float64(p.g) * weight
				bsum += float64(p.b) * weight
				weightSum += weight
				selected++
			}
		}
	}
	confidence := 0.0
	if selected > 0 {
		confidence = clamp(weightSum/float64(selected), 0, 1)
	}
	if selected == 0 || confidence < cfg.MinNeutralWeight || rsum <= 1e-12 || gsum <= 1e-12 || bsum <= 1e-12 {
		return 1, 1, 1, confidence, nil
	}
	rGain := clamp(gsum/rsum, cfg.MinGain, cfg.MaxGain)
	bGain := clamp(gsum/bsum, cfg.MinGain, cfg.MaxGain)
	err = processRows(ctx, img.w, img.h, func(y int) {
		for x := 0; x < img.w; x++ {
			i := y*img.w + x
			img.pix[i].r *= float32(rGain)
			img.pix[i].b *= float32(bGain)
		}
	})
	if err != nil {
		return rGain, 1, bGain, confidence, err
	}
	return rGain, 1, bGain, confidence, nil
}

func (img *linearImage) autoExposure(ctx context.Context, cfg ExposureConfig) (float64, float64, error) {
	black, white, adjustment, err := img.prepareExposure(ctx, cfg)
	if err != nil || !adjustment.enabled {
		return black, white, err
	}
	err = processRows(ctx, img.w, img.h, func(y int) {
		for x := 0; x < img.w; x++ {
			applyExposure(&img.pix[y*img.w+x], adjustment)
		}
	})
	return black, white, err
}

type exposureAdjustment struct {
	enabled     bool
	black       float64
	span        float64
	outputBlack float64
	outputSpan  float64
}

func (img *linearImage) prepareExposure(ctx context.Context, cfg ExposureConfig) (float64, float64, exposureAdjustment, error) {
	black, white, count, err := img.luminanceRange(ctx, cfg.BlackPercentile, cfg.WhitePercentile)
	if err != nil || count == 0 {
		return 0, 1, exposureAdjustment{}, err
	}
	if white-black < cfg.MinRange {
		mid := (black + white) / 2
		black = clamp01(mid - cfg.MinRange/2)
		white = clamp01(black + cfg.MinRange)
		black = clamp01(white - cfg.MinRange)
	}
	denom := white - black
	if denom <= 1e-12 {
		return black, white, exposureAdjustment{}, nil
	}
	return black, white, exposureAdjustment{
		enabled: true, black: black, span: denom,
		outputBlack: cfg.OutputBlack, outputSpan: cfg.OutputWhite - cfg.OutputBlack,
	}, nil
}

func applyExposure(p *pixel, adjustment exposureAdjustment) {
	currentY := luminance(*p)
	normalized := clamp01((float64(currentY) - adjustment.black) / adjustment.span)
	target := adjustment.outputBlack + normalized*adjustment.outputSpan
	applyLuminanceFrom(p, currentY, float32(target))
}

func (img *linearImage) toneCurve(ctx context.Context, strength float64) error {
	return processRows(ctx, img.w, img.h, func(y int) {
		for x := 0; x < img.w; x++ {
			applyToneCurve(&img.pix[y*img.w+x], strength)
		}
	})
}

func applyToneCurve(p *pixel, strength float64) {
	currentY := luminance(*p)
	yv := clamp01(float64(currentY))
	perceptual := clamp01((116*labF(yv) - 16) / 100)
	sCurve := perceptual * perceptual * (3 - 2*perceptual)
	targetL := perceptual + (sCurve-perceptual)*strength
	targetY := labInvF((targetL*100 + 16) / 116)
	applyLuminanceFrom(p, currentY, float32(targetY))
}

func (img *linearImage) adjustSaturation(ctx context.Context, cfg SaturationConfig) error {
	return processRows(ctx, img.w, img.h, func(y int) {
		for x := 0; x < img.w; x++ {
			applySaturation(&img.pix[y*img.w+x], cfg)
		}
	})
}

func applySaturation(p *pixel, cfg SaturationConfig) {
	yv := clamp01(float64(luminance(*p)))
	shadowWeight := clamp01((0.35 - yv) / 0.35)
	highlightWeight := clamp01((yv - 0.70) / 0.30)
	gain := cfg.Gain * (1 + cfg.ShadowBoost*shadowWeight - cfg.HighlightReduction*highlightWeight)
	l, a, b := linearRGBToLab(float64(p.r), float64(p.g), float64(p.b))
	setLabChromaInGamut(p, l, a, b, gain)
}

func (img *linearImage) applyGlobalAdjustments(ctx context.Context, exposure exposureAdjustment, toneStrength float64, saturation *SaturationConfig) error {
	return processRows(ctx, img.w, img.h, func(y int) {
		for x := 0; x < img.w; x++ {
			p := &img.pix[y*img.w+x]
			if exposure.enabled {
				applyExposure(p, exposure)
			}
			if toneStrength > 0 {
				applyToneCurve(p, toneStrength)
			}
			if saturation != nil {
				applySaturation(p, *saturation)
			}
		}
	})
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
			bin := int(math.Round(clamp01(float64(luminance(p))) * (histogramBins - 1)))
			hist[bin]++
			count++
		}
	}
	if count == 0 {
		return 0, 1, 0, nil
	}
	return histogramQuantile(hist[:], count, lowP), histogramQuantile(hist[:], count, highP), count, nil
}

func setLabChromaInGamut(p *pixel, l, a, b, gain float64) {
	r, g, blue := labToLinearRGB(l, a*gain, b*gain)
	if rgbInGamut(r, g, blue) {
		p.r, p.g, p.b = float32(r), float32(g), float32(blue)
		return
	}
	low, high := 0.0, gain
	for range 16 {
		mid := (low + high) / 2
		r, g, blue = labToLinearRGB(l, a*mid, b*mid)
		if rgbInGamut(r, g, blue) {
			low = mid
		} else {
			high = mid
		}
	}
	r, g, blue = labToLinearRGB(l, a*low, b*low)
	p.r, p.g, p.b = float32(clamp01(r)), float32(clamp01(g)), float32(clamp01(blue))
}

func rgbInGamut(r, g, b float64) bool {
	return r >= 0 && r <= 1 && g >= 0 && g <= 1 && b >= 0 && b <= 1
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
