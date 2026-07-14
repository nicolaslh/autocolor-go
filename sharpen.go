package autocolor

import (
	"context"
	"math"
)

func (img *linearImage) sharpen(ctx context.Context, cfg SharpenConfig) error {
	radius, kernel := gaussianKernel(cfg.Radius)
	ringDepth := min(img.h, len(kernel))
	ring := make([]float32, ringDepth*img.w)
	sourceLuminance := make([]float32, img.w)
	rowOffsets := make([]int, len(kernel))
	nextSourceRow := 0
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		neededMax := min(img.h-1, y+radius)
		for nextSourceRow <= neededMax {
			if err := checkContext(ctx); err != nil {
				return err
			}
			dst := ring[(nextSourceRow%ringDepth)*img.w:]
			img.luminanceRow(nextSourceRow, sourceLuminance)
			blurLuminanceRow(sourceLuminance, dst[:img.w], kernel, radius)
			nextSourceRow++
		}
		for k := -radius; k <= radius; k++ {
			sourceY := clampInt(y+k, 0, img.h-1)
			rowOffsets[k+radius] = (sourceY % ringDepth) * img.w
		}
		for x := 0; x < img.w; x++ {
			i := y*img.w + x
			originalY := luminance(img.pix[i])
			var blurred float32
			for k, rowOffset := range rowOffsets {
				blurred += ring[rowOffset+x] * kernel[k]
			}
			detail := originalY - blurred
			if math.Abs(float64(detail)) < cfg.Threshold {
				continue
			}
			target := originalY + float32(cfg.Amount)*detail
			applyLuminance(&img.pix[i], target)
		}
	}
	return nil
}

func gaussianKernel(sigma float64) (int, []float32) {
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
	return radius, kernel
}

func (img *linearImage) luminanceRow(y int, dst []float32) {
	rowStart := y * img.w
	for x := 0; x < img.w; x++ {
		dst[x] = luminance(img.pix[rowStart+x])
	}
}

func blurLuminanceRow(source, dst, kernel []float32, radius int) {
	width := len(source)
	leftEnd := min(radius, width)
	for x := 0; x < leftEnd; x++ {
		var value float32
		for k := -radius; k <= radius; k++ {
			value += source[clampInt(x+k, 0, width-1)] * kernel[k+radius]
		}
		dst[x] = value
	}
	interiorEnd := max(radius, width-radius)
	for x := radius; x < interiorEnd; x++ {
		var value float32
		base := x - radius
		for k, weight := range kernel {
			value += source[base+k] * weight
		}
		dst[x] = value
	}
	for x := max(leftEnd, interiorEnd); x < width; x++ {
		var value float32
		for k := -radius; k <= radius; k++ {
			value += source[clampInt(x+k, 0, width-1)] * kernel[k+radius]
		}
		dst[x] = value
	}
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
