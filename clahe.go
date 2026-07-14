package autocolor

import (
	"context"
	"math"
)

func (img *linearImage) clahe(ctx context.Context, cfg CLAHEConfig) error {
	tilesX := min(cfg.TilesX, img.w)
	tilesY := min(cfg.TilesY, img.h)
	tileW := (img.w + tilesX - 1) / tilesX
	tileH := (img.h + tilesY - 1) / tilesY
	maps := make([][]float64, tilesX*tilesY)

	for ty := 0; ty < tilesY; ty++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		for tx := 0; tx < tilesX; tx++ {
			x0, y0 := tx*tileW, ty*tileH
			x1, y1 := min(x0+tileW, img.w), min(y0+tileH, img.h)
			maps[ty*tilesX+tx] = img.claheMap(x0, y0, x1, y1, cfg.Bins, cfg.ClipLimit)
		}
	}

	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		fy := (float64(y)+0.5)/float64(tileH) - 0.5
		y0 := int(math.Floor(fy))
		wy := fy - float64(y0)
		y0, y1, wy := interpolationBounds(y0, wy, tilesY)
		for x := 0; x < img.w; x++ {
			fx := (float64(x)+0.5)/float64(tileW) - 0.5
			x0 := int(math.Floor(fx))
			wx := fx - float64(x0)
			x0, x1, wx := interpolationBounds(x0, wx, tilesX)
			p := &img.pix[y*img.w+x]
			oldY := clamp01(luminance(*p))
			bin := int(math.Round(oldY * float64(cfg.Bins-1)))
			top := lerp(maps[y0*tilesX+x0][bin], maps[y0*tilesX+x1][bin], wx)
			bottom := lerp(maps[y1*tilesX+x0][bin], maps[y1*tilesX+x1][bin], wx)
			mapped := lerp(top, bottom, wy)
			applyLuminance(p, lerp(oldY, mapped, cfg.Strength))
		}
	}
	return nil
}

func (img *linearImage) claheMap(x0, y0, x1, y1, bins int, clipLimit float64) []float64 {
	hist := make([]int, bins)
	count := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			p := img.pix[y*img.w+x]
			if p.a <= 0.01 {
				continue
			}
			bin := int(math.Round(clamp01(luminance(p)) * float64(bins-1)))
			hist[bin]++
			count++
		}
	}
	result := make([]float64, bins)
	if count == 0 {
		for i := range result {
			result[i] = float64(i) / float64(bins-1)
		}
		return result
	}

	limit := max(1, int(math.Round(clipLimit*float64(count)/float64(bins))))
	excess := 0
	for i, n := range hist {
		if n > limit {
			excess += n - limit
			hist[i] = limit
		}
	}
	for i := range hist {
		hist[i] += excess / bins
	}
	for i := 0; i < excess%bins; i++ {
		hist[(i*bins)/(excess%bins)]++
	}

	denom := 0
	for _, n := range hist {
		denom += n
	}
	cdfMin := 0
	for _, n := range hist {
		cdfMin += n
		if n > 0 {
			break
		}
	}
	cumulative := 0
	for i, n := range hist {
		cumulative += n
		if denom == cdfMin {
			result[i] = float64(i) / float64(bins-1)
		} else {
			result[i] = clamp01(float64(cumulative-cdfMin) / float64(denom-cdfMin))
		}
	}
	return result
}

func interpolationBounds(low int, weight float64, count int) (int, int, float64) {
	if low < 0 {
		return 0, 0, 0
	}
	if low >= count-1 {
		return count - 1, count - 1, 0
	}
	return low, low + 1, weight
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
