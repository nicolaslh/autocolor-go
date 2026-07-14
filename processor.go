package autocolor

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
)

const histogramBins = 4096

type Processor struct {
	config Config
}

// Report contains measurements made while processing an image.
type Report struct {
	RedGain    float64
	GreenGain  float64
	BlueGain   float64
	BlackPoint float64
	WhitePoint float64
}

func New(config Config) (*Processor, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return &Processor{config: config}, nil
}

// AutoColor processes an image with DefaultConfig.
func AutoColor(ctx context.Context, src image.Image) (*image.NRGBA, error) {
	p, err := New(DefaultConfig())
	if err != nil {
		return nil, err
	}
	return p.Process(ctx, src)
}

func (p *Processor) Process(ctx context.Context, src image.Image) (*image.NRGBA, error) {
	dst, _, err := p.ProcessWithReport(ctx, src)
	return dst, err
}

func (p *Processor) ProcessWithReport(ctx context.Context, src image.Image) (*image.NRGBA, Report, error) {
	var report Report
	if src == nil {
		return nil, report, fmt.Errorf("autocolor: nil source image")
	}
	work, err := newLinearImage(ctx, src)
	if err != nil {
		return nil, report, err
	}
	report.RedGain, report.GreenGain, report.BlueGain = 1, 1, 1
	if p.config.WhiteBalance.Enabled {
		report.RedGain, report.GreenGain, report.BlueGain, err = work.whiteBalance(ctx, p.config.WhiteBalance)
		if err != nil {
			return nil, report, err
		}
	}
	if p.config.Exposure.Enabled {
		report.BlackPoint, report.WhitePoint, err = work.autoExposure(ctx, p.config.Exposure)
		if err != nil {
			return nil, report, err
		}
	}
	if p.config.Tone.Enabled && p.config.Tone.Strength > 0 {
		if err = work.toneCurve(ctx, p.config.Tone.Strength); err != nil {
			return nil, report, err
		}
	}
	if p.config.Saturation.Enabled && (p.config.Saturation.Gain != 1 || p.config.Saturation.ShadowBoost > 0 || p.config.Saturation.HighlightReduction > 0) {
		if err = work.adjustSaturation(ctx, p.config.Saturation); err != nil {
			return nil, report, err
		}
	}
	if p.config.CLAHE.Enabled && p.config.CLAHE.Strength > 0 {
		if err = work.clahe(ctx, p.config.CLAHE); err != nil {
			return nil, report, err
		}
	}
	if p.config.Sharpen.Enabled && p.config.Sharpen.Amount > 0 {
		if err = work.sharpen(ctx, p.config.Sharpen); err != nil {
			return nil, report, err
		}
	}
	out, err := work.nrgba(ctx)
	return out, report, err
}

type pixel struct {
	r, g, b, a float64
}

type linearImage struct {
	w, h int
	pix  []pixel
}

func newLinearImage(ctx context.Context, src image.Image) (*linearImage, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("autocolor: source image is empty")
	}
	img := &linearImage{w: w, h: h, pix: make([]pixel, w*h)}
	for y := 0; y < h; y++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			img.pix[y*w+x] = pixel{
				r: srgbToLinear(float64(c.R) / 255),
				g: srgbToLinear(float64(c.G) / 255),
				b: srgbToLinear(float64(c.B) / 255),
				a: float64(c.A) / 255,
			}
		}
	}
	return img, nil
}

func (img *linearImage) nrgba(ctx context.Context) (*image.NRGBA, error) {
	out := image.NewNRGBA(image.Rect(0, 0, img.w, img.h))
	for y := 0; y < img.h; y++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		for x := 0; x < img.w; x++ {
			p := img.pix[y*img.w+x]
			i := out.PixOffset(x, y)
			out.Pix[i+0] = byte(math.Round(255 * linearToSRGB(clamp01(p.r))))
			out.Pix[i+1] = byte(math.Round(255 * linearToSRGB(clamp01(p.g))))
			out.Pix[i+2] = byte(math.Round(255 * linearToSRGB(clamp01(p.b))))
			out.Pix[i+3] = byte(math.Round(255 * clamp01(p.a)))
		}
	}
	return out, nil
}

func srgbToLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func linearToSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

func luminance(p pixel) float64 {
	return 0.2126*p.r + 0.7152*p.g + 0.0722*p.b
}

func applyLuminance(p *pixel, target float64) {
	y := luminance(*p)
	if y <= 1e-12 {
		p.r, p.g, p.b = target, target, target
		return
	}
	s := target / y
	p.r = clamp01(p.r * s)
	p.g = clamp01(p.g * s)
	p.b = clamp01(p.b * s)
}

func clamp(v, low, high float64) float64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

func clamp01(v float64) float64 { return clamp(v, 0, 1) }

func checkContext(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return fmt.Errorf("autocolor: %w", ctx.Err())
	default:
		return nil
	}
}
