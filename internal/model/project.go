package model

import "sort"

// Library kinds: actors, scenes and props shared by every film.
var LibraryKinds = []string{"actor", "scene", "prop"}

// Project is one short film on the director's board. Its takes are not stored here: they are the jobs
// tagged with the project and shot, which keeps the browser's saves and the render queue apart.
type Project struct {
	ID              string              `json:"id"`
	Title           string              `json:"title"`
	Created         float64             `json:"created"`
	Updated         float64             `json:"updated"`
	Rev             int                 `json:"rev"`
	Aspect          string              `json:"aspect"`
	Quality         string              `json:"quality"`
	Sound           string              `json:"sound"`
	Style           string              `json:"style"`
	Skill           string              `json:"skill"`     // the look it is made in (internal/skills), "" = none chosen, "auto" = the AI still has to choose
	SkillWhy        string              `json:"skill_why"` // why the AI chose it, "" when the user did
	Story           string              `json:"story"`
	Board           string              `json:"board"` // the sketched storyboard (分镜草稿) AI 拆分镜 follows, one panel per shot
	Logline         string              `json:"logline"`
	Cards           []Card              `json:"cards"`
	Shots           []Shot              `json:"shots"`
	Music           Music               `json:"music"`
	LibraryMigrated bool                `json:"library_migrated"`
	Cast            map[string][]string `json:"cast"`
}

// Card is a film's own material: a style picture, music, a sound (actors / scenes / props live in the library).
type Card struct {
	ID   string `json:"id"`
	Type string `json:"type"` // image | audio
	Src  string `json:"src"`
	Name string `json:"name"`
	Role string `json:"role"`
	Note string `json:"note"`
}

// Shot is one storyboard shot.
type Shot struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Seconds  float64   `json:"seconds"`
	Text     string    `json:"text"`
	Dialogue string    `json:"dialogue"`
	Cards    []string  `json:"cards"`
	Refs     []ShotRef `json:"refs"`
	Link     string    `json:"link"` // cut | chain (接上一镜) | extend (无缝续拍)
	Prompt   string    `json:"prompt"`
	Chosen   OptStr    `json:"chosen"`
	Keys     []ShotKey `json:"keys"`            // keyframes: pictures the shot must pass through
	Board    string    `json:"board,omitempty"` // a sketch of this shot's framing (分镜草稿), sent along as a reference; each panel is one cut inside the shot
	Adv      *ShotAdv  `json:"adv,omitempty"`   // 高级设置; nil = nothing set
}

// ShotKey is one keyframe of a shot: its first frame, its last frame, or a frame At seconds in ("mid").
type ShotKey struct {
	Src string  `json:"src"`
	Pos string  `json:"pos"` // first | last | mid
	At  float64 `json:"at,omitempty"`
}

// ShotRef ticks one library entry for a shot, with the files to send this time.
type ShotRef struct {
	ID    string   `json:"id"`
	Items []string `json:"items"`
}

// Music is the film's music bed.
type Music struct {
	Card   OptStr  `json:"card"`
	Volume float64 `json:"volume"`
}

// Entry is one actor, scene or prop with its reference files.
type Entry struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Note        string  `json:"note"`
	Items       []Item  `json:"items"`
	Created     float64 `json:"created"`
	Updated     float64 `json:"updated"`
	FromProject string  `json:"from_project,omitempty"`
}

// Item is one file of a library entry.
type Item struct {
	ID    string `json:"id"`
	Type  string `json:"type"` // image | audio
	Src   string `json:"src"`
	Label string `json:"label"`
}

// Keyframes are the keyframes a render of the shot uses: a shot that carries on from the one before takes its
// opening from there (接上一镜 drops its own first frame, 无缝续拍 every keyframe). Frames in between come in time order.
func (shot *Shot) Keyframes(chained, extend bool) (first, last string, mids []ShotKey) {
	if extend {
		return "", "", nil
	}
	for _, k := range shot.Keys {
		switch k.Pos {
		case "first":
			if !chained {
				first = k.Src
			}
		case "last":
			last = k.Src
		case "mid":
			mids = append(mids, k)
		}
	}
	sort.SliceStable(mids, func(a, b int) bool { return mids[a].At < mids[b].At })
	return first, last, mids
}

// Normalize fills nil lists and maps, so the JSON has [] and {} where the old files did.
func (p *Project) Normalize() {
	if p.Cards == nil {
		p.Cards = []Card{}
	}
	if p.Shots == nil {
		p.Shots = []Shot{}
	}
	for i := range p.Shots {
		if p.Shots[i].Cards == nil {
			p.Shots[i].Cards = []string{}
		}
		if p.Shots[i].Refs == nil {
			p.Shots[i].Refs = []ShotRef{}
		}
		if p.Shots[i].Keys == nil {
			p.Shots[i].Keys = []ShotKey{}
		}
		for k := range p.Shots[i].Refs {
			if p.Shots[i].Refs[k].Items == nil {
				p.Shots[i].Refs[k].Items = []string{}
			}
		}
	}
	if p.Cast == nil {
		p.Cast = map[string][]string{}
	}
	for _, k := range LibraryKinds {
		if p.Cast[k] == nil {
			p.Cast[k] = []string{}
		}
	}
}

// Normalize fills a nil item list.
func (e *Entry) Normalize() {
	if e.Items == nil {
		e.Items = []Item{}
	}
}
