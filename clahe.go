package autocolor

import (
	"context"
	"math"
)

func (img *linearImage) clahe(ctx context.Context, cfg CLAHEConfig) error {
	tilesX := min(cfg.TilesX, img.w)
	tilesY := min(cfg.TilesY, img.h)
	maps := make([][]float64, tilesX*tilesY)
	xCenters := make([]float64, tilesX)
	yCenters := make([]float64, tilesY)
	for tx := range tilesX {
		x0, x1 := tx*img.w/tilesX, (tx+1)*img.w/tilesX
		xCenters[tx] = float64(x0+x1-1) / 2
	}
	for ty := range tilesY {
		y0, y1 := ty*img.h/tilesY, (ty+1)*img.h/tilesY
		yCenters[ty] = float64(y0+y1-1) / 2
	}

	for ty := 0; ty < tilesY; ty++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		for tx := 0; tx < tilesX; tx++ {
			x0, y0 := tx*img.w/tilesX, ty*img.h/tilesY
			x1, y1 := (tx+1)*img.w/tilesX, (ty+1)*img.h/tilesY
			maps[ty*tilesX+tx] = img.claheMap(x0, y0, x1, y1, cfg.Bins, cfg.ClipLimit)
		}
	}

	xInterpolation := interpolationTable(img.w, xCenters)
	yInterpolation := interpolationTable(img.h, yCenters)
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return err
		}
		yi := yInterpolation[y]
		for x := 0; x < img.w; x++ {
			xi := xInterpolation[x]
			p := &img.pix[y*img.w+x]
			oldY := clamp01(float64(luminance(*p)))
			bin := int(math.Round(oldY * float64(cfg.Bins-1)))
			top := lerp(maps[yi.low*tilesX+xi.low][bin], maps[yi.low*tilesX+xi.high][bin], xi.weight)
			bottom := lerp(maps[yi.high*tilesX+xi.low][bin], maps[yi.high*tilesX+xi.high][bin], xi.weight)
			mapped := lerp(top, bottom, yi.weight)
			applyLuminance(p, float32(lerp(oldY, mapped, cfg.Strength)))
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
			bin := int(math.Round(clamp01(float64(luminance(p))) * float64(bins-1)))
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

	limit := max(1, int(math.Ceil(clipLimit*float64(count)/float64(bins))))
	excess := 0
	for i, n := range hist {
		if n > limit {
			excess += n - limit
			hist[i] = limit
		}
	}
	redistributeExcess(hist, limit, excess)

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

func redistributeExcess(hist []int, limit, excess int) {
	for excess > 0 {
		eligible := 0
		for _, n := range hist {
			if n < limit {
				eligible++
			}
		}
		if eligible == 0 {
			return
		}
		share := max(1, excess/eligible)
		for i := range hist {
			if hist[i] >= limit || excess == 0 {
				continue
			}
			add := min(share, limit-hist[i], excess)
			hist[i] += add
			excess -= add
		}
	}
}

type interpolation struct {
	low, high int
	weight    float64
}

func interpolationTable(length int, centers []float64) []interpolation {
	result := make([]interpolation, length)
	high := 1
	for position := range length {
		p := float64(position)
		if len(centers) == 1 || p <= centers[0] {
			result[position] = interpolation{low: 0, high: 0}
			continue
		}
		if p >= centers[len(centers)-1] {
			last := len(centers) - 1
			result[position] = interpolation{low: last, high: last}
			continue
		}
		for centers[high] < p {
			high++
		}
		low := high - 1
		weight := (p - centers[low]) / (centers[high] - centers[low])
		result[position] = interpolation{low: low, high: high, weight: weight}
	}
	return result
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
