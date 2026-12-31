// Package skills holds the looks a film can be made in (日系平涂, 真人电影 …): for each, how it looks and how to
// plan, move, shoot and sound it. The AI gets the part that belongs to the step it is doing (splitting the story,
// writing one shot's prompt); the fixed steps around it are in internal/prompts.
//
// A skill is one Markdown file: name / about / fits / avoid between two --- lines, then the sections look, storyboard,
// shot and sound. The texts are this project's own (MiniMax's genre skills are written for its own agent and
// tools, and their repository states no license for them).
package skills

import (
	"embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

//go:embed builtin/*.md
var builtin embed.FS

//go:embed craft/sketch-board.md
var sketchBoard string

// Board is how to turn a rough storyboard drawing into one video of several shots (the 分镜草稿 recipe): not a look,
// so it is not in All. Read is for reading the drawing, Write for writing the prompt.
var Board = loadBoard(sketchBoard)

func loadBoard(file string) (b struct{ Read, Write string }) {
	// a checkout on Windows has \r\n line ends
	_, text, ok := strings.Cut(strings.ReplaceAll(file, "\r\n", "\n"), "\n## read\n")
	if b.Read, b.Write, _ = strings.Cut(text, "\n## write\n"); !ok || b.Write == "" {
		panic("craft/sketch-board.md: sections missing")
	}
	b.Read, b.Write = strings.TrimSpace(b.Read), strings.TrimSpace(b.Write)
	return b
}

// Skill is one look.
type Skill struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	About      string   `json:"about"`
	Fits       string   `json:"-"` // what it is good for, for the AI that picks one (prompts.PickLook)
	Avoid      []string `json:"-"` // words that contradict the look when a prompt claims them
	Look       string   `json:"-"`
	Storyboard string   `json:"-"`
	Shot       string   `json:"-"`
	Sound      string   `json:"-"`
}

// Auto in a film's look means that the AI still has to choose one (prompts.PickLook).
const Auto = "auto"

var all = load()

func load() []Skill {
	files, err := builtin.ReadDir("builtin")
	if err != nil {
		panic(err)
	}
	var out []Skill
	for _, f := range files {
		b, err := builtin.ReadFile("builtin/" + f.Name())
		if err != nil {
			panic(err)
		}
		s, err := Parse(strings.TrimSuffix(f.Name(), ".md"), string(b))
		if err != nil {
			panic(f.Name() + ": " + err.Error())
		}
		out = append(out, s)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

// All lists the skills.
func All() []Skill { return all }

// Get finds a skill; ok is false for "" and for one this version does not have.
func Get(id string) (s Skill, ok bool) {
	for _, s := range all {
		if s.ID == id {
			return s, true
		}
	}
	return Skill{}, false
}

// Parse reads a skill file.
func Parse(id, text string) (Skill, error) {
	s := Skill{ID: id}
	parts := strings.SplitN(strings.ReplaceAll(text, "\r\n", "\n"), "---\n", 3)
	if len(parts) != 3 || strings.TrimSpace(parts[0]) != "" {
		return s, fmt.Errorf("no --- header")
	}
	for _, line := range strings.Split(parts[1], "\n") {
		k, v, _ := strings.Cut(line, ":")
		switch v = strings.TrimSpace(v); strings.TrimSpace(k) {
		case "name":
			s.Name = v
		case "about":
			s.About = v
		case "fits":
			s.Fits = v
		case "avoid":
			for _, w := range strings.Split(v, ",") {
				if w = strings.TrimSpace(w); w != "" {
					s.Avoid = append(s.Avoid, w)
				}
			}
		}
	}
	for _, sec := range strings.Split("\n"+parts[2], "\n## ")[1:] {
		head, body, _ := strings.Cut(sec, "\n")
		body = strings.TrimSpace(body)
		switch strings.TrimSpace(head) {
		case "look":
			s.Look = body
		case "storyboard":
			s.Storyboard = body
		case "shot":
			s.Shot = body
		case "sound":
			s.Sound = body
		default:
			return s, fmt.Errorf("unknown section %q", head)
		}
	}
	if s.Name == "" || s.Look == "" || s.Shot == "" {
		return s, fmt.Errorf("name, look and shot are required")
	}
	return s, nil
}

// negated: "no film grain", "not photorealistic", "without any 3D CG look", "avoids …"
var negated = regexp.MustCompile(`(?i)\b(no|not|non|never|without|avoid\w*|free of|instead of|rather than)\b[^.;:]*$`)

// Contradictions are the words of Avoid that text claims; naming one to rule it out is fine.
func (s Skill) Contradictions(text string) []string {
	var out []string
	for _, w := range s.Avoid {
		for _, at := range regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(w)+`\b`).FindAllStringIndex(text, -1) {
			if !negated.MatchString(text[max(0, at[0]-80):at[0]]) {
				out = append(out, w)
				break
			}
		}
	}
	return out
}
