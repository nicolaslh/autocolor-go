package autocolor

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
)

const histogramBins = 4096

type Processor struct {
	config Config
}

// Report contains measurements made while processing an image. A zero
// WhiteBalanceConfidence means automatic white balance was intentionally skipped.
type Report struct {
	RedGain                float64
	GreenGain              float64
	BlueGain               float64
	WhiteBalanceConfidence float64
	BlackPoint             float64
	WhitePoint             float64
}

func New(config Config) (*Processor, error) {
	if config.Exposure.Enabled && config.Exposure.OutputBlack == 0 && config.Exposure.OutputWhite == 0 {
		config.Exposure.OutputWhite = 1
	}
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

// AutoColor16 processes an image with DefaultConfig and preserves 16-bit output precision.
func AutoColor16(ctx context.Context, src image.Image) (*image.NRGBA64, error) {
	p, err := New(DefaultConfig())
	if err != nil {
		return nil, err
	}
	return p.Process16(ctx, src)
}

func (p *Processor) Process(ctx context.Context, src image.Image) (*image.NRGBA, error) {
	dst, _, err := p.ProcessWithReport(ctx, src)
	return dst, err
}

func (p *Processor) ProcessWithReport(ctx context.Context, src image.Image) (*image.NRGBA, Report, error) {
	work, report, err := p.processLinear(ctx, src)
	if err != nil {
		return nil, report, err
	}
	out, err := work.nrgba(ctx)
	return out, report, err
}

// Process16 runs the same pipeline as Process and returns true 16-bit samples.
func (p *Processor) Process16(ctx context.Context, src image.Image) (*image.NRGBA64, error) {
	dst, _, err := p.ProcessWithReport16(ctx, src)
	return dst, err
}

func (p *Processor) ProcessWithReport16(ctx context.Context, src image.Image) (*image.NRGBA64, Report, error) {
	work, report, err := p.processLinear(ctx, src)
	if err != nil {
		return nil, report, err
	}
	out, err := work.nrgba64(ctx)
	return out, report, err
}

func (p *Processor) processLinear(ctx context.Context, src image.Image) (*linearImage, Report, error) {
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
		report.RedGain, report.GreenGain, report.BlueGain, report.WhiteBalanceConfidence, err = work.whiteBalance(ctx, p.config.WhiteBalance)
		if err != nil {
			return nil, report, err
		}
	}
	var exposure exposureAdjustment
	if p.config.Exposure.Enabled {
		report.BlackPoint, report.WhitePoint, exposure, err = work.prepareExposure(ctx, p.config.Exposure)
		if err != nil {
			return nil, report, err
		}
	}
	toneStrength := 0.0
	if p.config.Tone.Enabled && p.config.Tone.Strength > 0 {
		toneStrength = p.config.Tone.Strength
	}
	var saturation *SaturationConfig
	if p.config.Saturation.Enabled && (p.config.Saturation.Gain != 1 || p.config.Saturation.ShadowBoost > 0 || p.config.Saturation.HighlightReduction > 0) {
		saturation = &p.config.Saturation
	}
	if exposure.enabled || toneStrength > 0 || saturation != nil {
		if err = work.applyGlobalAdjustments(ctx, exposure, toneStrength, saturation); err != nil {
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
	return work, report, nil
}

type pixel struct {
	r, g, b, a float32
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
	switch typed := src.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			if err := checkContext(ctx); err != nil {
				return nil, err
			}
			for x := 0; x < w; x++ {
				i := typed.PixOffset(b.Min.X+x, b.Min.Y+y)
				img.pix[y*w+x] = pixel{
					r: srgb16ToLinear[uint16(typed.Pix[i+0])*257],
					g: srgb16ToLinear[uint16(typed.Pix[i+1])*257],
					b: srgb16ToLinear[uint16(typed.Pix[i+2])*257],
					a: float32(typed.Pix[i+3]) / 255,
				}
			}
		}
		return img, nil
	case *image.NRGBA64:
		for y := 0; y < h; y++ {
			if err := checkContext(ctx); err != nil {
				return nil, err
			}
			for x := 0; x < w; x++ {
				i := typed.PixOffset(b.Min.X+x, b.Min.Y+y)
				r := binary.BigEndian.Uint16(typed.Pix[i+0 : i+2])
				g := binary.BigEndian.Uint16(typed.Pix[i+2 : i+4])
				blue := binary.BigEndian.Uint16(typed.Pix[i+4 : i+6])
				a := binary.BigEndian.Uint16(typed.Pix[i+6 : i+8])
				img.pix[y*w+x] = pixel{
					r: srgb16ToLinear[r], g: srgb16ToLinear[g], b: srgb16ToLinear[blue], a: float32(a) / 65535,
				}
			}
		}
		return img, nil
	}
	for y := 0; y < h; y++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		for x := 0; x < w; x++ {
			c := color.NRGBA64Model.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA64)
			img.pix[y*w+x] = pixel{
				r: srgb16ToLinear[c.R],
				g: srgb16ToLinear[c.G],
				b: srgb16ToLinear[c.B],
				a: float32(c.A) / 65535,
			}
		}
	}
	return img, nil
}

func (img *linearImage) nrgba(ctx context.Context) (*image.NRGBA, error) {
	out := image.NewNRGBA(image.Rect(0, 0, img.w, img.h))
	err := processRows(ctx, img.w, img.h, func(y int) {
		for x := 0; x < img.w; x++ {
			p := img.pix[y*img.w+x]
			i := out.PixOffset(x, y)
			out.Pix[i+0] = uint8((uint32(linearToSRGB16(p.r)) + 128) / 257)
			out.Pix[i+1] = uint8((uint32(linearToSRGB16(p.g)) + 128) / 257)
			out.Pix[i+2] = uint8((uint32(linearToSRGB16(p.b)) + 128) / 257)
			out.Pix[i+3] = uint8(math.Round(255 * float64(clamp01f(p.a))))
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (img *linearImage) nrgba64(ctx context.Context) (*image.NRGBA64, error) {
	out := image.NewNRGBA64(image.Rect(0, 0, img.w, img.h))
	err := processRows(ctx, img.w, img.h, func(y int) {
		for x := 0; x < img.w; x++ {
			p := img.pix[y*img.w+x]
			i := out.PixOffset(x, y)
			binary.BigEndian.PutUint16(out.Pix[i+0:i+2], linearToSRGB16(p.r))
			binary.BigEndian.PutUint16(out.Pix[i+2:i+4], linearToSRGB16(p.g))
			binary.BigEndian.PutUint16(out.Pix[i+4:i+6], linearToSRGB16(p.b))
			binary.BigEndian.PutUint16(out.Pix[i+6:i+8], uint16(math.Round(65535*float64(clamp01f(p.a)))))
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var (
	srgb16ToLinear [65536]float32
	linear16ToSRGB [65536]float32
)

func init() {
	for i := range srgb16ToLinear {
		v := float64(i) / 65535
		srgb16ToLinear[i] = float32(srgbToLinear(v))
		linear16ToSRGB[i] = float32(linearToSRGB(v))
	}
}

func linearToSRGB16(v float32) uint16 {
	scaled := 65535 * float64(clamp01f(v))
	low := int(math.Floor(scaled))
	if low >= 65535 {
		return 65535
	}
	fraction := float32(scaled - float64(low))
	encoded := linear16ToSRGB[low] + (linear16ToSRGB[low+1]-linear16ToSRGB[low])*fraction
	return uint16(math.Round(65535 * float64(encoded)))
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

func luminance(p pixel) float32 {
	return 0.2126*p.r + 0.7152*p.g + 0.0722*p.b
}

func applyLuminance(p *pixel, target float32) {
	applyLuminanceFrom(p, luminance(*p), target)
}

func applyLuminanceFrom(p *pixel, current, target float32) {
	target = clamp01f(target)
	if current <= 1e-8 {
		p.r, p.g, p.b = target, target, target
		return
	}
	s := target / current
	p.r, p.g, p.b = compressChroma(target, p.r*s, p.g*s, p.b*s)
}

func compressChroma(y, r, g, b float32) (float32, float32, float32) {
	k := float32(1)
	for _, v := range [...]float32{r, g, b} {
		c := v - y
		if c > 0 {
			k = min(k, (1-y)/c)
		} else if c < 0 {
			k = min(k, -y/c)
		}
	}
	k = clamp01f(k)
	return y + (r-y)*k, y + (g-y)*k, y + (b-y)*k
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

func clamp01f(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func checkContext(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return fmt.Errorf("autocolor: %w", ctx.Err())
	default:
		return nil
	}
}
