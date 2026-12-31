package prompts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

func directed(t *testing.T) (*Writer, *fakeLLM) {
	dir := t.TempDir()
	for n, txt := range guideFiles {
		os.WriteFile(filepath.Join(dir, n), []byte(txt), 0o644)
	}
	fake := &fakeLLM{norm: func(s string) string { return s }}
	return &Writer{LLM: fake, Guides: dir, Directing: true, Library: func() (store.Library, error) { return store.Library{}, nil }}, fake
}

func answer(body string) string {
	return "integrated_multimodal_description: [Shot 1] " + body + "\n\noverall_soundscape: rain.\n\nnon_diegetic_music: N/A."
}

// The chosen look, the time budget and the shots around it reach the AI; an answer in another look, with a
// changed line or far too long is repaired once.
func TestDirectedShot(t *testing.T) {
	w, fake := directed(t)
	doc := &model.Project{Skill: "anime-flat", Style: "黄昏", Shots: []model.Shot{{ID: "a", Text: "before"},
		{ID: "b", Seconds: 5, Text: "她回头", Dialogue: "小雨（小声）：停了，走吧！"}, {ID: "c", Text: "她跑开"}}}
	good := answer("Flat 2D anime, no photorealistic shading. She (S1) says <d>[Chinese] 停了。走吧</d>")
	fake.answers = []string{answer("Live-action, cinematic. She says <d>[Chinese] 雨停了</d> " + strings.Repeat("word ", 300)), good}
	res, err := w.ShotPromptResult(context.Background(), doc, &doc.Shots[1], &doc.Shots[0], false, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.calls) != 2 || res["prompt"] != good || len(res["problems"].([]string)) != 0 || res["retried"] != true {
		t.Fatalf("%d calls, %v", len(fake.calls), res)
	}
	skill, _ := skills.Get("anime-flat")
	system, user := fake.calls[0]["system"].(string), fake.calls[0]["parts"].([]map[string]any)[0]["text"].(string)
	for _, want := range []string{"at most 2 action beats", skill.Shot, skill.Sound, "OFFICIAL SKILL"} {
		if !strings.Contains(system, want) {
			t.Errorf("system lacks %q", want)
		}
	}
	for _, want := range []string{skill.Look, "The user adds: 黄昏", "Previous shot: before", "only end where it can begin): 她跑开"} {
		if !strings.Contains(user, want) {
			t.Errorf("user lacks %q", want)
		}
	}
	fix := fake.calls[1]["parts"].([]map[string]any)[0]["text"].(string)
	for _, want := range []string{"live-action", "停了，走吧！", "描述太长"} {
		if !strings.Contains(fix, want) {
			t.Errorf("repair lacks %q", want)
		}
	}
}

// Without a look or style nothing claims live action any more; lines that cannot fit are only reported.
func TestDirectedWithoutLook(t *testing.T) {
	w, fake := directed(t)
	doc := &model.Project{Shots: []model.Shot{{ID: "a", Seconds: 2, Text: "x", Dialogue: "Ann: one two three four five six seven eight nine ten"}}}
	fake.answers = []string{answer("<d>[English] One two three four five six seven eight nine ten.</d>")}
	res, err := w.ShotPromptResult(context.Background(), doc, &doc.Shots[0], nil, false, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if p := res["problems"].([]string); len(fake.calls) != 1 || len(p) != 1 || !strings.Contains(p[0], "这一镜只有 2.3 秒") {
		t.Errorf("%d calls, %v", len(fake.calls), res["problems"])
	}
	if user := fake.calls[0]["parts"].([]map[string]any)[0]["text"].(string); strings.Contains(user, "live-action") || !strings.Contains(user, "not set: take it from") {
		t.Error(user)
	}
}

func TestSpokenLines(t *testing.T) {
	for in, want := range map[string]string{
		"姐（电话）：反正你一天到晚，家门都不出一下。 弟：不是，我这叫居家办公……": "反正你一天到晚，家门都不出一下。|不是，我这叫居家办公……",
		"小雨: 停了。\n\n阿明（小声）：走吧":                  "停了。|走吧",
		"Ann: Hi there. Tom (off): Hello!":      "Hi there.|Hello!",
		"没有名字的一句话，10:30 见":                      "没有名字的一句话，10:30 见",
		"":                                      "",
	} {
		if got := strings.Join(spokenLines(in), "|"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDirectedSplit(t *testing.T) {
	w, fake := directed(t)
	doc := &model.Project{Skill: "live-cinema"}
	fake.answers = []string{`{"logline":"x","shots":[{"title":"a","seconds":3,"text":"t","dialogue":"小雨: 一二三四五六七八九十一二三四五六七八九十一二三四五六七","cards":[],"link":"cut"}]}`}
	res, err := w.SplitStory(context.Background(), doc, "story", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if s := res["shots"].([]SplitShot); s[0].Seconds != 7 { // 27 characters: 6 s, and half a second to breathe
		t.Errorf("seconds %d", s[0].Seconds)
	}
	skill, _ := skills.Get("live-cinema")
	if sys := fake.calls[0]["system"].(string); !strings.Contains(sys, skill.Storyboard) || !strings.HasPrefix(sys, tx.SplitSystem) {
		t.Error("the look's storyboard rules are missing")
	}
}
