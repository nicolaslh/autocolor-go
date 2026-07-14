package autocolor

import (
	"context"
	"math"
)

func (img *linearImage) sharpen(ctx context.Context, cfg SharpenConfig) error {
	blurred, err := img.gaussianBlurLuminance(ctx, cfg.Radius)
	if err != nil {
		return err
	}
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		for x := 0; x < img.w; x++ {
			i := y*img.w + x
			originalY := luminance(img.pix[i])
			detail := originalY - blurred[i]
			if math.Abs(float64(detail)) < cfg.Threshold {
				continue
			}
			target := originalY + float32(cfg.Amount)*detail
			applyLuminance(&img.pix[i], target)
		}
	}
	return nil
}

func (img *linearImage) gaussianBlurLuminance(ctx context.Context, sigma float64) ([]float32, error) {
	radius := max(1, int(math.Ceil(3*sigma)))
	kernel := make([]float32, radius*2+1)
	var sum float64
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		kernel[i+radius] = float32(v)
		sum += v
	}
	for i := range kernel {
		kernel[i] /= float32(sum)
	}

	tmp := make([]float32, len(img.pix))
	out := make([]float32, len(img.pix))
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		for x := 0; x < img.w; x++ {
			var value float32
			for k := -radius; k <= radius; k++ {
				src := img.pix[y*img.w+clampInt(x+k, 0, img.w-1)]
				weight := kernel[k+radius]
				value += luminance(src) * weight
			}
			tmp[y*img.w+x] = value
		}
	}
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		for x := 0; x < img.w; x++ {
			var value float32
			for k := -radius; k <= radius; k++ {
				src := tmp[clampInt(y+k, 0, img.h-1)*img.w+x]
				weight := kernel[k+radius]
				value += src * weight
			}
			out[y*img.w+x] = value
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
