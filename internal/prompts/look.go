package prompts

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

// LookPick is the look the AI chose for a film, and why (in the interface language).
type LookPick struct {
	Skill string `json:"skill"`
	Why   string `json:"why"`
}

const (
	lookPictures = 4 // pictures shown to the AI: they decide between drawn and filmed
	lookStory    = 3000
)

const lookSystem = `You choose the look of a short film from a fixed list.
Decide in this order:
1. What the user says about the style wins.
2. The attached pictures are the film's characters and places: the look must be of the same kind (flat drawn, 3D, cut
   paper, collage, filmed people). Looks marked "follows the pictures" fit any kind.
3. Then the story: its genre, mood and purpose.
Do not choose an unusual look only to be interesting; when two fit, take the more ordinary one.
Output ONLY JSON: {"look": "<id from the list>", "reason": "<one short sentence in %s, for the user: what in the story or the pictures decided it>"}

Looks:
%s`

// PickLook has the AI choose one of the looks for a film. story replaces the saved one ("" keeps it).
func (w *Writer) PickLook(ctx context.Context, doc *model.Project, story, lang string) (LookPick, error) {
	lib, err := w.library()
	if err != nil {
		return LookPick{}, err
	}
	if strings.TrimSpace(story) == "" {
		story = doc.Story
	}
	parts := []string{}
	add := func(head, text string) {
		if text = strings.TrimSpace(text); text != "" {
			parts = append(parts, head+text)
		}
	}
	add("What the user says about the style: ", doc.Style)
	add("Story:\n", prefix(story, lookStory))
	add("Logline: ", doc.Logline)
	var shots []string
	for _, s := range doc.Shots {
		if t := strings.TrimSpace(s.Text + " " + s.Dialogue); t != "" {
			shots = append(shots, "- "+t)
		}
	}
	add("Shots:\n", prefix(strings.Join(shots, "\n"), lookStory))
	images, names := w.lookPictures(doc, lib)
	if len(parts) == 0 && len(images) == 0 {
		return LookPick{}, llm.Error("先写几句故事，AI 才能选画风")
	}
	if len(names) > 0 {
		add("The attached pictures are, in order: ", strings.Join(names, "; "))
	}
	var list []string
	for _, s := range skills.All() {
		list = append(list, fmt.Sprintf("- %s: %s Good for: %s.", s.ID, firstSentence(s.Look), s.Fits))
	}
	l, ok := tx.CardLang[lang]
	if !ok {
		l = tx.CardLang["zh"]
	}
	system, user, temp := fmt.Sprintf(lookSystem, l[0], strings.Join(list, "\n")), strings.Join(parts, "\n\n"), 0.2
	for try := 0; ; try++ {
		answer, err := w.chat(ctx, system, user, images, &temp)
		if err != nil {
			return LookPick{}, err
		}
		data, err := extractJSON(answer)
		m, _ := data.(map[string]any)
		if s, ok := skills.Get(strings.TrimSpace(pyStr(m["look"]))); err == nil && ok {
			return LookPick{Skill: s.ID, Why: prefix(strings.TrimSpace(pyStr(m["reason"])), 200)}, nil
		}
		if try == 1 {
			return LookPick{}, llm.Error("AI 没有选出画风，再试一次，或者自己选一种")
		}
		user += "\n\nYour previous answer did not name a look from the list. Answer with the JSON only, using an id exactly as listed."
	}
}

// lookPictures are the film's own style pictures, then those of the cast the shots use, then of the rest.
func (w *Writer) lookPictures(doc *model.Project, lib store.Library) (paths, names []string) {
	seen := map[string]bool{}
	take := func(src, name, role string) {
		if src == "" || seen[src] || len(paths) >= lookPictures {
			return
		}
		seen[src] = true
		if p, err := w.Planner.Refs.Resolve(src); err == nil {
			paths, names = append(paths, p), append(names, name+" ("+roleName(role)+")")
		}
	}
	for _, c := range doc.Cards {
		if c.Type == "image" {
			take(c.Src, c.Name, c.Role)
		}
	}
	for i := range doc.Shots {
		for _, c := range library.ShotCards(lib, doc, &doc.Shots[i]) {
			if c.Type == "image" {
				take(c.Src, c.Name, c.Role)
			}
		}
	}
	if doc.Cast == nil { // no cast chosen: ByName would give the whole library
		return paths, names
	}
	entries := library.ByName(lib, doc.Cast)
	order := make([]string, 0, len(entries))
	for n := range entries {
		order = append(order, n)
	}
	sort.Strings(order)
	for _, n := range order {
		e := entries[n]
		for _, c := range library.ResolveRefs(lib, []model.ShotRef{{ID: e.ID, Items: library.DefaultItems(e)}}) {
			if c.Type == "image" {
				take(c.Src, c.Name, c.Role)
			}
		}
	}
	return paths, names
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i >= 0 {
		return s[:i+1]
	}
	return s
}
