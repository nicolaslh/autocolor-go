package autocolor

import "math"

const (
	d65X = 0.95047
	d65Y = 1.00000
	d65Z = 1.08883
)

func linearRGBToLab(r, g, b float64) (float64, float64, float64) {
	x := (0.4124564*r + 0.3575761*g + 0.1804375*b) / d65X
	y := (0.2126729*r + 0.7151522*g + 0.0721750*b) / d65Y
	z := (0.0193339*r + 0.1191920*g + 0.9503041*b) / d65Z
	fx, fy, fz := labF(x), labF(y), labF(z)
	return 116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)
}

func labToLinearRGB(l, a, b float64) (float64, float64, float64) {
	fy := (l + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	x := d65X * labInvF(fx)
	y := d65Y * labInvF(fy)
	z := d65Z * labInvF(fz)
	return 3.2404542*x - 1.5371385*y - 0.4985314*z,
		-0.9692660*x + 1.8760108*y + 0.0415560*z,
		0.0556434*x - 0.2040259*y + 1.0572252*z
}

func labF(t float64) float64 {
	delta := 6.0 / 29
	if t > delta*delta*delta {
		return math.Cbrt(t)
	}
	return t/(3*delta*delta) + 4.0/29
}

func labInvF(t float64) float64 {
	delta := 6.0 / 29
	if t > delta {
		return t * t * t
	}
	return 3 * delta * delta * (t - 4.0/29)
}
