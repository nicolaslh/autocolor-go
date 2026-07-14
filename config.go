package autocolor

import "fmt"

// Config controls the deterministic auto-color pipeline.
// Percentiles are expressed as values in [0, 1].
type Config struct {
	WhiteBalance WhiteBalanceConfig
	Exposure     ExposureConfig
	Tone         ToneConfig
	Saturation   SaturationConfig
	CLAHE        CLAHEConfig
	Sharpen      SharpenConfig
}

type WhiteBalanceConfig struct {
	Enabled        bool
	LowPercentile  float64
	HighPercentile float64
	MinGain        float64
	MaxGain        float64
	// MinNeutralWeight skips correction when virtually every selected pixel is highly saturated.
	MinNeutralWeight float64
}

type ExposureConfig struct {
	Enabled         bool
	BlackPercentile float64
	WhitePercentile float64
	// MinRange prevents nearly flat images from being stretched excessively.
	MinRange float64
	// OutputBlack and OutputWhite reserve linear-light headroom for print.
	OutputBlack float64
	OutputWhite float64
}

type ToneConfig struct {
	Enabled bool
	// Strength blends an S-curve into perceptual L* luminance, in [0, 1].
	Strength float64
}

type SaturationConfig struct {
	Enabled bool
	Gain    float64
	// ShadowBoost and HighlightReduction adapt chroma by luminance.
	ShadowBoost        float64
	HighlightReduction float64
}

type CLAHEConfig struct {
	Enabled   bool
	TilesX    int
	TilesY    int
	Bins      int
	ClipLimit float64
	Strength  float64
}

type SharpenConfig struct {
	Enabled   bool
	Radius    float64
	Amount    float64
	Threshold float64
}

// DefaultConfig returns conservative, print-oriented settings.
func DefaultConfig() Config {
	return Config{
		WhiteBalance: WhiteBalanceConfig{
			Enabled: true, LowPercentile: 0.05, HighPercentile: 0.95,
			MinGain: 0.67, MaxGain: 1.50, MinNeutralWeight: 0.005,
		},
		Exposure: ExposureConfig{
			Enabled: true, BlackPercentile: 0.01, WhitePercentile: 0.99,
			MinRange: 0.08, OutputBlack: 0.0008, OutputWhite: 0.98,
		},
		Tone: ToneConfig{Enabled: true, Strength: 0.30},
		Saturation: SaturationConfig{
			Enabled: true, Gain: 1.08, ShadowBoost: 0.04, HighlightReduction: 0.10,
		},
		CLAHE: CLAHEConfig{
			Enabled: false, TilesX: 8, TilesY: 8, Bins: 256, ClipLimit: 2, Strength: 0.35,
		},
		Sharpen: SharpenConfig{Enabled: true, Radius: 0.8, Amount: 0.7, Threshold: 0.004},
	}
}

func (c Config) Validate() error {
	if c.WhiteBalance.Enabled {
		if err := percentileRange("white balance", c.WhiteBalance.LowPercentile, c.WhiteBalance.HighPercentile); err != nil {
			return err
		}
		if c.WhiteBalance.MinGain <= 0 || c.WhiteBalance.MaxGain < c.WhiteBalance.MinGain {
			return fmt.Errorf("autocolor: invalid white-balance gain range")
		}
		if !inUnit(c.WhiteBalance.MinNeutralWeight) {
			return fmt.Errorf("autocolor: white-balance minimum neutral weight must be in [0, 1]")
		}
	}
	if c.Exposure.Enabled {
		if err := percentileRange("exposure", c.Exposure.BlackPercentile, c.Exposure.WhitePercentile); err != nil {
			return err
		}
		if c.Exposure.MinRange <= 0 || c.Exposure.MinRange > 1 {
			return fmt.Errorf("autocolor: exposure minimum range must be in (0, 1]")
		}
		if c.Exposure.OutputBlack < 0 || c.Exposure.OutputWhite > 1 || c.Exposure.OutputBlack >= c.Exposure.OutputWhite {
			return fmt.Errorf("autocolor: exposure output range must satisfy 0 <= black < white <= 1")
		}
	}
	if c.Tone.Enabled && !inUnit(c.Tone.Strength) {
		return fmt.Errorf("autocolor: tone strength must be in [0, 1]")
	}
	if c.Saturation.Enabled && (c.Saturation.Gain < 0 || c.Saturation.ShadowBoost < 0 || c.Saturation.HighlightReduction < 0 || c.Saturation.HighlightReduction > 1) {
		return fmt.Errorf("autocolor: invalid saturation settings")
	}
	if c.CLAHE.Enabled && (c.CLAHE.TilesX < 1 || c.CLAHE.TilesY < 1 || c.CLAHE.Bins < 2 || c.CLAHE.Bins > 4096 || c.CLAHE.ClipLimit < 1 || !inUnit(c.CLAHE.Strength)) {
		return fmt.Errorf("autocolor: invalid CLAHE settings")
	}
	if c.Sharpen.Enabled && (c.Sharpen.Radius <= 0 || c.Sharpen.Amount < 0 || c.Sharpen.Threshold < 0) {
		return fmt.Errorf("autocolor: invalid sharpen settings")
	}
	return nil
}

func percentileRange(name string, low, high float64) error {
	if low < 0 || high > 1 || low >= high {
		return fmt.Errorf("autocolor: %s percentiles must satisfy 0 <= low < high <= 1", name)
	}
	return nil
}

func inUnit(v float64) bool { return v >= 0 && v <= 1 }
