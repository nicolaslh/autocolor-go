package autocolor

import (
	"context"
	"math"
)

func (img *linearImage) sharpen(ctx context.Context, cfg SharpenConfig) error {
	blurred, err := img.gaussianBlur(ctx, cfg.Radius)
	if err != nil {
		return err
	}
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		for x := 0; x < img.w; x++ {
			i := y*img.w + x
			original := img.pix[i]
			if math.Abs(luminance(original)-luminance(blurred[i])) < cfg.Threshold {
				continue
			}
			img.pix[i].r = clamp01(original.r + cfg.Amount*(original.r-blurred[i].r))
			img.pix[i].g = clamp01(original.g + cfg.Amount*(original.g-blurred[i].g))
			img.pix[i].b = clamp01(original.b + cfg.Amount*(original.b-blurred[i].b))
		}
	}
	return nil
}

func (img *linearImage) gaussianBlur(ctx context.Context, sigma float64) ([]pixel, error) {
	radius := max(1, int(math.Ceil(3*sigma)))
	kernel := make([]float64, radius*2+1)
	var sum float64
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		kernel[i+radius] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}

	tmp := make([]pixel, len(img.pix))
	out := make([]pixel, len(img.pix))
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		for x := 0; x < img.w; x++ {
			var p pixel
			for k := -radius; k <= radius; k++ {
				src := img.pix[y*img.w+clampInt(x+k, 0, img.w-1)]
				weight := kernel[k+radius]
				p.r += src.r * weight
				p.g += src.g * weight
				p.b += src.b * weight
				p.a += src.a * weight
			}
			tmp[y*img.w+x] = p
		}
	}
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		for x := 0; x < img.w; x++ {
			var p pixel
			for k := -radius; k <= radius; k++ {
				src := tmp[clampInt(y+k, 0, img.h-1)*img.w+x]
				weight := kernel[k+radius]
				p.r += src.r * weight
				p.g += src.g * weight
				p.b += src.b * weight
				p.a += src.a * weight
			}
			out[y*img.w+x] = p
		}
	}
	return out, nil
}

func clampInt(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
