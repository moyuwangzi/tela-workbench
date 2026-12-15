package prompts

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

func (w *Writer) library() (store.Library, error) {
	if w.Library == nil {
		return store.Library{}, nil
	}
	return w.Library()
}

func roleName(role string) string {
	if n, ok := tx.RoleNames[role]; ok {
		return n
	}
	return role
}

func orNone(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

func (w *Writer) cardsBrief(doc *model.Project, lib store.Library) string {
	var lines []string
	for _, c := range doc.Cards {
		if c.Role == "music" {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s (%s, %s): %s", c.Name, roleName(c.Role), c.Type, orNone(c.Note, "no description")))
	}
	if shared := library.Brief(lib, doc.Cast); shared != "" {
		lines = append(lines, shared)
	}
	return orNone(strings.Join(lines, "\n"), "(no cards)")
}

// SplitShot is one shot the AI planned.
type SplitShot struct {
	Title    string          `json:"title"`
	Seconds  int             `json:"seconds"`
	Text     string          `json:"text"`
	Dialogue string          `json:"dialogue"`
	Cards    []string        `json:"cards"`
	Refs     []model.ShotRef `json:"refs"`
	Link     string          `json:"link"`
}

// SplitStory has the AI break a story into shots.
func (w *Writer) SplitStory(ctx context.Context, doc *model.Project, story string, total float64, count int) (map[string]any, error) {
	lib, err := w.library()
	if err != nil {
		return nil, err
	}
	user := "Story idea:\n" + strings.TrimSpace(story) + "\n\nVisual style for the whole film: " + orNone(doc.Style, "not set") +
		"\nAvailable cards:\n" + w.cardsBrief(doc, lib) + "\n\nTotal duration: about " + strconv.FormatFloat(math.RoundToEven(total), 'f', 0, 64) + " seconds."
	if count > 0 {
		user += fmt.Sprintf(" Use exactly %d shots.", count)
	}
	temp := 0.8
	answer, err := w.chat(ctx, tx.SplitSystem, user, nil, &temp)
	if err != nil {
		return nil, err
	}
	data, err := extractJSON(answer)
	if err != nil {
		return nil, err
	}
	obj, isObj := data.(map[string]any)
	var shots []any
	if isObj {
		shots, _ = obj["shots"].([]any)
	} else {
		shots, _ = data.([]any)
	}
	if len(shots) == 0 {
		return nil, llm.Error("AI 没有给出分镜，再试一次")
	}
	names := map[string]string{}
	for _, c := range doc.Cards {
		if c.Role != "music" {
			names[c.Name] = c.ID
		}
	}
	entries := library.ByName(lib, doc.Cast)
	out := []SplitShot{}
	for i, raw := range shots {
		s, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		secs := 4.0
		if v := pyStr(s["seconds"]); v != "" {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return nil, llm.Error("AI 给的镜头时长看不懂：%s", v)
			}
			secs = f
		}
		var picked []string
		cards := []string{}
		refs := []model.ShotRef{}
		seen := map[string]bool{}
		list, _ := s["cards"].([]any)
		for _, x := range list {
			n, _ := x.(string)
			picked = append(picked, n)
			if id, ok := names[n]; ok {
				cards = append(cards, id)
			}
		}
		for _, n := range picked {
			if seen[n] {
				continue
			}
			seen[n] = true
			if e, ok := entries[n]; ok {
				if _, own := names[n]; !own {
					if items := library.DefaultItems(e); len(items) > 0 {
						refs = append(refs, model.ShotRef{ID: e.ID, Items: items})
					}
				}
			}
		}
		link := "cut"
		if i > 0 && s["link"] == "chain" {
			link = "chain"
		}
		out = append(out, SplitShot{Title: prefix(pyStr(s["title"]), 40), Seconds: max(2, min(15, int(secs))),
			Text: pyStr(s["text"]), Dialogue: pyStr(s["dialogue"]), Cards: cards, Refs: refs, Link: link})
	}
	logline := ""
	if isObj {
		logline = pyStr(obj["logline"])
	}
	return map[string]any{"logline": logline, "shots": out}, nil
}

// ShotPrompt compiles one storyboard shot into an H3 prompt. Labels follow director.ShotMaterials.
func (w *Writer) ShotPrompt(ctx context.Context, doc *model.Project, shot, prev *model.Shot, chained bool, firstFrame string, extend bool) (string, error) {
	res, err := w.ShotPromptResult(ctx, doc, shot, prev, chained, firstFrame, extend)
	if err != nil {
		return "", err
	}
	p, _ := res["prompt"].(string)
	return p, nil
}

// ShotPromptResult is ShotPrompt with the checks' problems, for the page.
func (w *Writer) ShotPromptResult(ctx context.Context, doc *model.Project, shot, prev *model.Shot, chained bool, firstFrame string, extend bool) (Result, error) {
	lib, err := w.library()
	if err != nil {
		return nil, err
	}
	used := library.ShotCards(lib, doc, shot)
	var pics, voices []library.Material
	for _, c := range used {
		if c.Type == "image" {
			pics = append(pics, c)
		}
		if c.Type == "audio" && (c.Role == "voice" || c.Role == "sound") {
			voices = append(voices, c)
		}
	}
	secs := shot.Seconds
	if secs == 0 {
		secs = 4
	}
	seconds := float64(media.FramesFor(secs)) / media.FPS
	story := []string{"Visual style for the whole film: " + orNone(doc.Style, "live-action, cinematic"),
		"Film logline: " + orNone(doc.Logline, "(none)"),
		"This shot (" + f2(seconds) + " s): " + shot.Text}
	if shot.Dialogue != "" {
		story = append(story, "Spoken lines (keep verbatim): "+shot.Dialogue)
	}
	if prev != nil {
		story = append(story, "Previous shot: "+prev.Text)
	}
	var names []string
	for _, c := range used {
		names = append(names, "- "+c.Name+": "+c.Note)
	}
	user := strings.Join(story, "\n")
	if len(names) > 0 {
		user += "\nCards in this shot:\n" + strings.Join(names, "\n")
	}
	base := []string{tx.CommonVideoRules, "Target duration: " + f2(seconds) + " seconds.",
		"This is ONE shot of a longer film: keep to a single continuous shot unless the text asks for a cut."}
	if extend {
		anchor := float64(recipes.ExtendAnchor) / media.FPS
		total := float64(media.FramesFor(float64(recipes.ExtendAnchor+media.FramesFor(seconds))/media.FPS)) / media.FPS
		base[1] = "Target duration: " + f2(total) + " seconds."
		base = append(base, "The first "+f2(anchor)+" seconds are the end of the previous shot, locked as they are (picture and "+
			"sound); the shot carries on from there without a cut, in the same place and light, continuing the "+
			"action, the camera move and the sound. Describe what happens from "+f2(anchor)+" s on.")
	} else if chained {
		base = append(base, "The shot continues directly from the final frame of the previous shot (supplied to the model "+
			"as the first frame): no cut at the start, same place, light and positions; continue the action.")
	}
	var frameOnly []string
	if firstFrame != "" {
		frameOnly = []string{firstFrame}
	}
	if len(pics) > 0 || len(voices) > 0 {
		var images []string
		for _, c := range pics {
			p, err := w.Planner.Refs.Resolve(c.Src)
			if err != nil {
				return nil, err
			}
			images = append(images, p)
		}
		if firstFrame != "" {
			images = append(images, firstFrame)
			base = append(base, "The LAST attached image is the previous shot's final frame. It has no label: never "+
				"reference it, just continue from it.")
		}
		var lines, tags, picTags []string
		for i, c := range pics {
			role := "reference"
			if n, ok := tx.RoleNames[c.Role]; ok {
				role = n
			}
			lines = append(lines, fmt.Sprintf("- <Picture %d>: card '%s' (%s) — %s", i+1, c.Name, role, c.Note))
			picTags = append(picTags, fmt.Sprintf("<Picture %d>", i+1))
		}
		for i, c := range voices {
			role := "None" // Python's str(ROLE_NAMES.get(role)) for a role it does not know
			if n, ok := tx.RoleNames[c.Role]; ok {
				role = n
			}
			lines = append(lines, fmt.Sprintf("- <Audio %d>: card '%s' (%s) — %s", i+1, c.Name, role, c.Note))
			tags = append(tags, fmt.Sprintf("<Audio %d>", i+1))
		}
		base = append(base, "Mode: full-reference (six sections). Materials in label order:\n"+strings.Join(lines, "\n")+
			"\nThe attached pictures are, in order: "+strings.Join(picTags, ", ")+
			". Characters keep fully_preserved identity and outfit; locations keep their look.")
		system, err := w.withGuide(strings.Join(base, "\n"), true)
		if err != nil {
			return nil, err
		}
		return w.write(ctx, system, user, images, "ref", append(picTags, tags...), "", nil)
	}
	switch {
	case extend:
		base = append(base, "Mode: T2VA. Start directly with the three core fields; no alignment instruction. The attached "+
			"image is the previous shot's final frame, for reference only: never label or reference it.")
		system, err := w.withGuide(strings.Join(base, "\n"), false)
		if err != nil {
			return nil, err
		}
		return w.write(ctx, system, user, frameOnly, "base", nil, "", nil)
	case chained:
		base = append(base, "Mode: I2VA. The first line MUST be exactly:\n"+tx.I2VLine+"\nthen a blank line, then the three "+
			"core fields. <Picture 1> is the previous shot's final frame.")
		system, err := w.withGuide(strings.Join(base, "\n"), false)
		if err != nil {
			return nil, err
		}
		return w.write(ctx, system, user, frameOnly, "base", []string{"<Picture 1>"}, tx.I2VLine, nil)
	}
	base = append(base, "Mode: T2VA. Start directly with the three core fields; no alignment instruction.")
	system, err := w.withGuide(strings.Join(base, "\n"), false)
	if err != nil {
		return nil, err
	}
	return w.write(ctx, system, user, nil, "base", nil, "", nil)
}

var cardRoles = map[string]bool{"character": true, "scene": true, "prop": true, "style": true}

// AnalyzeCard has the AI name and describe a picture as a card, in the interface language.
func (w *Writer) AnalyzeCard(ctx context.Context, path, lang string) (map[string]any, error) {
	l, ok := tx.CardLang[lang]
	if !ok {
		l = tx.CardLang["zh"]
	}
	system := strings.NewReplacer("{lang}", l[0], "{examples}", l[1]).Replace(tx.AnalyzeSystem)
	temp := 0.3
	answer, err := w.chat(ctx, system, "Describe this picture.", []string{path}, &temp)
	if err != nil {
		return nil, err
	}
	data, err := extractJSON(answer)
	if err != nil {
		return nil, err
	}
	m, ok := data.(map[string]any)
	if !ok {
		return nil, llm.Error("AI 返回的结构化结果格式不对，再试一次")
	}
	role, _ := m["role"].(string)
	if !cardRoles[role] {
		role = "character"
	}
	return map[string]any{"name": prefix(pyStr(m["name"]), 40), "role": role, "note": pyStr(m["note"])}, nil
}

// FrameEditPrompt writes the prompt of an 「AI 改首帧」 job from the user's idea and the grabbed frame.
func (w *Writer) FrameEditPrompt(ctx context.Context, idea, frame string, ideogram bool) (string, error) {
	system := tx.FrameEditSystem
	if ideogram {
		system = tx.IdeogramEditSystem
	}
	res, err := w.write(ctx, system, "The edit (may be in Chinese): "+idea, []string{frame}, "image", nil, "", nil)
	if err != nil {
		return "", err
	}
	p, _ := res["prompt"].(string)
	return p, nil
}
