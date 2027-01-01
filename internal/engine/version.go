package engine

import (
	"regexp"
	"strconv"
)

// What a tela version brings that the workbench uses (the first version that has it).
const (
	TelaRequestLoras   = "0.5.23" // `lora=none` + `lora=<file>` in a request: another LoRA without a restart
	TelaSpectral       = "0.5.23" // --spectral on
	TelaSpectralSpeed  = "0.5.24" // --spectral speed
	TelaLiteCa         = "0.5.24" // --step-cache liteca
	TelaRefVSR         = "0.5.24" // TaoMate-RefVSR through --latent-upscaler
	TelaIdeogramCanvas = "0.5.24" // Ideogram 4.6 --canvas / --mask / --denoise
	TelaIdleUnload     = "0.5.26" // tela serve --idle-unload-seconds: frees the GPU after a quiet spell
	TelaLivePreview    = "0.5.26" // GET /v1/videos/{id}/preview: the render so far, while it runs
	TelaRefCache       = "0.5.14" // ref-cache: the reference pictures' keys and values are computed once
	TelaImagePreview   = "0.6.3"  // stream + partial_images on /v1/images/generations: a still's live preview
	TelaPrefixNoiseAug = "0.6.0"  // prefix-noise-aug: a little noise on the frames a 续拍 carries over
)

var reVersion = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// TelaAtLeast says whether version ("0.5.25", "v0.5.25", "tela 0.5.25") is want or newer; an unknown
// version is not.
func TelaAtLeast(version, want string) bool {
	a, b := reVersion.FindStringSubmatch(version), reVersion.FindStringSubmatch(want)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return true
}
