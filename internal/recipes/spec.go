// Package recipes maps what a beginner wants to make onto tela requests.
//
// A recipe names its material slots; the slot order fixes the reference labels (<Picture N>, <Video N>,
// <Audio N>) the prompt must use. The same spec is sent to the browser, so the page and the backend never
// disagree about a slot. The specs and their texts live in recipes.json.
package recipes

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed recipes.json
var specJSON []byte

// SlotSpec is one material slot of a recipe.
type SlotSpec struct {
	Key   string `json:"key"`
	Type  string `json:"type"` // image | video | audio
	Label string `json:"label"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
	Tag   string `json:"tag"` // Picture | Video | Audio
	Hint  string `json:"hint"`
}

// Recipe is one way of making something.
type Recipe struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"` // image | video
	Name         string     `json:"name"`
	Slots        []SlotSpec `json:"slots"`
	AspectFrom   string     `json:"aspect_from"`
	AspectLock   bool       `json:"aspect_lock"`
	NativeOnly   bool       `json:"native_only"`
	Lift         bool       `json:"lift"` // 超清 is offered
	Remake       string     `json:"remake"`
	Refine       *bool      `json:"refine"` // false = no 二采
	GuideVideo   bool       `json:"guide_video"`
	Extend       bool       `json:"extend"`
	Dub          bool       `json:"dub"`
	WholeVideo   bool       `json:"whole_video"`
	Control      bool       `json:"control"`
	SoundOptions []string   `json:"sound_options"`

	raw map[string]any // everything, as sent to the browser
}

// NoRefine reports whether the recipe's takes cannot get a 二采 pass.
func (r *Recipe) NoRefine() bool { return r.Refine != nil && !*r.Refine }

type mpTables struct {
	Video, Image, H3Image, Ideogram, Remake map[string]float64
}

type spec struct {
	Recipes        []json.RawMessage             `json:"recipes"`
	IdeogramGuides map[string]any                `json:"ideogram_guides"`
	ControlModes   map[string]string             `json:"control_modes"`
	SoundLabel     map[string]string             `json:"sound_label"`
	VideoAspects   []string                      `json:"video_aspects"`
	ImageAspects   []string                      `json:"image_aspects"`
	Aspects        map[string][2]float64         `json:"aspects"`
	MP             map[string]map[string]float64 `json:"mp"`
	VideoShort     map[string]int                `json:"video_short"`
}

var (
	all            []*Recipe
	byID           = map[string]*Recipe{}
	ideogramGuides map[string]any
	controlModes   map[string]string
	soundLabel     map[string]string
	// VideoAspects and ImageAspects are the 画幅 choices; Aspects maps each to W:H.
	VideoAspects, ImageAspects []string
	Aspects                    map[string][2]float64
	mp                         mpTables
)

func init() {
	var s spec
	if err := json.Unmarshal(specJSON, &s); err != nil {
		panic(fmt.Sprintf("recipes.json: %v", err))
	}
	for _, raw := range s.Recipes {
		r := &Recipe{}
		if err := json.Unmarshal(raw, r); err != nil {
			panic(fmt.Sprintf("recipes.json: %v", err))
		}
		json.Unmarshal(raw, &r.raw)
		all = append(all, r)
		byID[r.ID] = r
	}
	ideogramGuides, controlModes, soundLabel = s.IdeogramGuides, s.ControlModes, s.SoundLabel
	VideoAspects, ImageAspects, Aspects = s.VideoAspects, s.ImageAspects, s.Aspects
	videoShort = s.VideoShort
	mp = mpTables{Video: s.MP["video"], Image: s.MP["image"], H3Image: s.MP["h3_image"], Ideogram: s.MP["ideogram"], Remake: s.MP["remake"]}
}

// ByID finds a recipe (nil when unknown).
func ByID(id string) *Recipe { return byID[id] }

// All lists the recipes in menu order.
func All() []*Recipe { return all }

// videoShort: the video levels set by their short side, as MiniMax-H3 itself sizes them (768p, and 2K =
// 1440p; the long side rounds down to a multiple of 32: 16:9 is 1344×768 and 2560×1440). Their entries in
// mp.Video are only the nominal size at 16:9.
var videoShort map[string]int

// VideoMP is the pixel budget of 草稿 / 标准 / 精细 (and nominally 1MP / 2K) for videos.
func VideoMP() map[string]float64 { return mp.Video }

const (
	// H3ImageMaxSide is the long side limit of native MiniMax-H3-Image stills.
	H3ImageMaxSide = 4736
	// IdeogramMaxSide is Ideogram 4.6's long side limit.
	IdeogramMaxSide = 4096
	// ExtendAnchor is how many frames of a clip's end tela locks for 续拍 (39 + 51k with sound; 1.6 s).
	ExtendAnchor = 39
	// MaxFrames: past ~22 s one prompt starts repeating itself (and VRAM runs out). 532 frames = 22.2 s.
	MaxFrames = 17*31 + 5
	// MaxSeconds is the longest single clip.
	MaxSeconds = 22.0
	// liftSplit: 超清 runs the last steps at the lifted size.
	liftSplit = 2
	// ControlNetDefault names the ControlNet the error message asks for.
	controlNetName = "minimax_h3_fun_controlnet_union_2.0"
)

// controlStrength: how closely a take follows the structure video (strength, end).
var controlStrength = map[string][2]float64{"loose": {0.6, 0.6}, "medium": {1.0, 0.75}, "strict": {1.4, 0.9}}
