package settings

const keySpeed = "speed"

// Speed is 「设置 › 加速」: tela's newer speed-ups, each used only when the running tela has it and the job
// can take it (recipes/speed.go).
type Speed struct {
	// LiteCa: tela's step cache (--step-cache liteca, tela 0.5.24): 1.7-1.8x faster on 10+ step renders with
	// a deterministic sampler (the native 25 steps); slightly different pixels. On unless turned off.
	LiteCa bool `json:"liteca"`
	// Spectral: coarse-to-fine sampling (--spectral, tela 0.5.23; speed 0.5.24): off, on or speed.
	Spectral string `json:"spectral"`
	// Spark: tela's sparse attention on every video (--spark on). Big stills and Viggle Remake use it anyway.
	// On unless turned off: at 1344x768, 8 steps, whole renders were 1.15x (3 s), 1.3x (4.5 s) and
	// 1.4x (8 s) faster with the same framing, motion and faces.
	Spark bool `json:"spark"`
	// RefCache: reference pictures are worked out on the first step and reused after (--ref-cache dna).
	RefCache bool `json:"ref_cache"`
}

// DefaultSpeed is what a new install uses.
var DefaultSpeed = Speed{LiteCa: true, Spectral: "off", Spark: true}

// Speed reads the setting (the default when none is saved).
func (s Store) Speed() Speed {
	v := DefaultSpeed
	s.DB.GetSetting(keySpeed, &v)
	if v.Spectral != "on" && v.Spectral != "speed" {
		v.Spectral = "off"
	}
	return v
}

// SetSpeed saves it.
func (s Store) SetSpeed(v Speed) error { return s.DB.PutSetting(keySpeed, v) }
