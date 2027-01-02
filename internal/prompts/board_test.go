package prompts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

func boardAnswer(body string) string {
	return "subject_definitions:\n<Subject 1> is the woman in <Picture 1>.\n<Picture 2> is a storyboard reference for [Shot 1] to [Shot 3].\n\n" +
		"summary:\nx\n\nretention_analysis:\n<Picture 2>: reference.\n\ndetailed_description:\n" + body +
		"\n\noverall_soundscape:\nrain\n\nnon_diegetic_music:\nN/A"
}

func TestBoardProblems(t *testing.T) {
	good := "Anime. [Shot 1] A wide view. [Shot 2] At 00:02.500, the shot cuts to a hand, the one from [Shot 1]. [Shot 3] At 5.2 seconds, it cuts to her face."
	for _, c := range []struct{ body, want string }{
		{good, ""},
		{strings.Replace(good, "[Shot 3] At 5.2 seconds, it", "It", 1), "草稿有 3 格，写了 2 个镜头"},
		{strings.Replace(good, "At 00:02.500, the", "The", 1), "[Shot 2] 的切换时间不对"},
		{strings.Replace(good, "At 5.2", "At 9.5", 1), "[Shot 3] 的切换时间不对"},
		{strings.Replace(good, "At 5.2", "At 2.0", 1), "[Shot 3] 的切换时间不对"},
	} {
		got := strings.Join(boardProblems(boardAnswer(c.body), 3, 8, "<Picture 2>"), " ")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%q: %q, want %q", c.body, got, c.want)
		}
	}
	if got := boardProblems(strings.Replace(boardAnswer(good), "a storyboard reference", "a drawing", 1), 3, 8, "<Picture 2>"); len(got) != 1 {
		t.Errorf("the drawing is not declared: %v", got)
	}
}

func TestBoardCamera(t *testing.T) {
	wish := "1，镜头不动。2，镜头缓慢推近她的脸。"
	for _, c := range []struct{ body, want string }{
		{"[Shot 1] A wide view, the framing stays fixed. [Shot 2] At 00:03.000, the camera pushes in with large amplitude to her face.", ""},
		{"[Shot 1] The camera pushes in with large amplitude. [Shot 2] At 00:03.000, the camera tracks with her at matched speed.", ""},
		{"[Shot 1] A wide view. [Shot 2] At 00:03.000, the camera pushes in with small amplitude.", "[Shot 2] 要求的运镜写得太小"},
		{"[Shot 1] A wide view. [Shot 2] At 00:03.000, the camera pushes in while the background stays still.", "[Shot 2] 写了运镜，又说画面不动"},
		{"[Shot 1] A wide view. [Shot 2] At 00:03.000, her face.", "没有写出要求的运镜"},
	} {
		if got := strings.Join(boardCamera(boardAnswer(c.body), wish), " "); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%q: %q, want %q", c.body, got, c.want)
		}
	}
}

// The AI reads the drawing first; the panels it finds go into the second call and fix the number of shots.
func TestBoardPrompt(t *testing.T) {
	w, fake := directed(t)
	dir := t.TempDir()
	var mats []recipes.Material
	var images, tags []string
	for i, n := range []string{"woman.png", "board.png"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		mats = append(mats, recipes.Material{Slot: []string{"refs", "board"}[i], Kind: "image", Path: p, Tag: []string{"<Picture 1>", "<Picture 2>"}[i]})
		images, tags = append(images, p), append(tags, mats[i].Tag)
	}
	panels := `{"panels": [{"framing": "low wide view", "placement": "legs left"}, {"framing": "close-up", "action": "a hand"}, {"framing": "medium"}]}`
	good := boardAnswer("Anime. [Shot 1] A. [Shot 2] At 00:02.000, B. [Shot 3] At 00:02.600, C.")
	fake.answers = []string{"no idea", panels, boardAnswer("Anime. [Shot 1] A."), good}
	res, err := w.boardPrompt(context.Background(), "User idea: x", "x", mats, images, tags, 3, "generate")
	if err != nil {
		t.Fatal(err)
	}
	if res["prompt"] != good || res["panels"] != 3 || res["retried"] != true || len(fake.calls) != 4 {
		t.Fatalf("%d calls, %v", len(fake.calls), res)
	}
	if p := res["problems"].([]string); len(p) != 1 || !strings.Contains(p[0], "镜头会一闪而过") {
		t.Errorf("3 panels in 3 s: %v", p)
	}
	system := fake.calls[2]["system"].(string)
	for _, want := range []string{"exactly 3 shots", "made from the storyboard <Picture 2>", skills.Board.Write, "OFFICIAL SKILL"} {
		if !strings.Contains(system, want) {
			t.Errorf("system lacks %q", want)
		}
	}
	if strings.Contains(system, "ONE continuous shot") {
		t.Error("a storyboard has cuts")
	}
	many := `{"panels": [` + strings.TrimSuffix(strings.Repeat(`{"framing": "x"},`, 10), ",") + `]}`
	fake.answers = []string{many}
	if _, err := w.boardPrompt(context.Background(), "x", "x", mats, images, tags, 20, "generate"); err == nil {
		t.Error("ten panels passed")
	}
}

// 导演台: with a sketched storyboard the story is split into one shot per panel, and asked again once when a
// panel is missing.
func TestSplitByBoard(t *testing.T) {
	w, fake := directed(t)
	up := t.TempDir()
	os.WriteFile(filepath.Join(up, "0123456789abcdef.png"), []byte("x"), 0o644)
	w.Planner = recipes.Planner{Refs: refs.Roots{Uploads: up}}
	doc := &model.Project{Skill: "live-cinema", Board: "u:0123456789abcdef.png"}
	panels := `{"panels": [{"framing": "low wide view", "placement": "legs left"}, {"framing": "close-up", "action": "a hand"}]}`
	one := `{"logline":"x","shots":[{"title":"a","seconds":3,"text":"低机位全景","cards":[],"link":"cut"}]}`
	two := `{"logline":"x","shots":[{"title":"a","seconds":3,"text":"低机位全景","cards":[]},{"title":"b","seconds":3,"text":"特写","cards":[],"link":"cut"}]}`
	for _, c := range []struct {
		answers      []string
		calls, shots int
	}{{[]string{panels, two}, 2, 2}, {[]string{panels, one, two}, 3, 2}, {[]string{panels, one, one}, 3, 1}} {
		fake.calls, fake.answers = nil, c.answers
		res, err := w.SplitStory(context.Background(), doc, "她撑伞走来", 6, 5)
		if err != nil {
			t.Fatal(err)
		}
		if got := res["shots"].([]SplitShot); len(got) != c.shots || len(fake.calls) != c.calls || res["panels"] != 2 {
			t.Errorf("%d shots in %d calls, panels %v", len(got), len(fake.calls), res["panels"])
		}
	}
	system, user := fake.calls[1]["system"].(string), fmt.Sprint(fake.calls[1]["parts"])
	if !strings.Contains(system, "plan exactly 2 shots") || !strings.Contains(user, "Panel 1 = shot 1; framing: low wide view") || strings.Contains(user, "exactly 5 shots") {
		t.Errorf("system …%s\nuser %s", system[len(system)-300:], user)
	}
	if read := fmt.Sprint(fake.calls[0]["parts"]); !strings.Contains(read, "她撑伞走来") {
		t.Errorf("the drawing is read without the story: %s", read)
	}
	doc.Board = "u:ffffffffffffffff.png"
	if _, err := w.SplitStory(context.Background(), doc, "x", 6, 0); err == nil {
		t.Error("a drawing that is gone passed")
	}
}

// A 导演台 shot with a sketch of its own: the drawing is read first, with the cast pictures before it, and its
// panels are the cuts of this one clip. The film's look and the lines are still checked.
func TestShotBoardPrompt(t *testing.T) {
	w, fake := directed(t)
	up := t.TempDir()
	for _, n := range []string{"0123456789abcdef.png", "00000000000000aa.png", "00000000000000bb.png"} {
		os.WriteFile(filepath.Join(up, n), []byte("x"), 0o644)
	}
	w.Planner = recipes.Planner{Refs: refs.Roots{Uploads: up}}
	w.Library = func() (store.Library, error) {
		return store.Library{"actor": {{ID: "a1", Name: "小雨", Note: "black bob", Items: []model.Item{{ID: "i1", Type: "image", Src: "u:00000000000000aa.png"}}}}}, nil
	}
	doc := &model.Project{Skill: "anime-flat", Cast: map[string][]string{"actor": {"a1"}}, Shots: []model.Shot{{ID: "p", Text: "before"},
		{ID: "s", Seconds: 6, Text: "1，她走来。2，她的脸。3，她坐下。", Dialogue: "小雨：停了。", Board: "u:0123456789abcdef.png",
			Refs: []model.ShotRef{{ID: "a1", Items: []string{"i1"}}}, Keys: []model.ShotKey{{Src: "u:00000000000000bb.png", Pos: "first"}}}}}
	panels := `{"panels": [{"framing": "low wide view", "placement": "legs left"}, {"framing": "close-up"}, {"framing": "medium"}]}`
	good := boardAnswer("Flat 2D anime. [Shot 1] A. [Shot 2] At 00:02.000, she says <d>[Chinese] 停了。</d> [Shot 3] At 00:04.000, C.")
	fake.answers = []string{panels, boardAnswer("Flat 2D anime. [Shot 1] A."), good}
	res, err := w.ShotPromptResult(context.Background(), doc, &doc.Shots[1], &doc.Shots[0], false, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if res["prompt"] != good || res["panels"] != 3 || res["retried"] != true || len(res["problems"].([]string)) != 0 || len(fake.calls) != 3 {
		t.Fatalf("%d calls, %v", len(fake.calls), res)
	}
	read := fake.calls[0]
	if n := len(read["parts"].([]map[string]any)); n != 3 || !strings.Contains(read["system"].(string), "<Picture 1>") || strings.Contains(fmt.Sprint(read["parts"]), "before") {
		t.Errorf("reading got %d parts: %v", n, read)
	}
	skill, _ := skills.Get("anime-flat")
	system, user := fake.calls[1]["system"].(string), fmt.Sprint(fake.calls[1]["parts"])
	for _, want := range []string{"made from the storyboard <Picture 2>: exactly 3 shots", skills.Board.Write, skill.Shot, "<Picture 3>: the opening frame", "The very first frame is given", "The spoken lines take"} {
		if !strings.Contains(system, want) {
			t.Errorf("system lacks %q", want)
		}
	}
	if strings.Contains(system, "single continuous shot") || strings.Contains(system, "one idea for the whole shot") {
		t.Error("the rules for one framing are still there")
	}
	if !strings.Contains(user, "Panel 3 = [Shot 3]; framing: medium") || !strings.Contains(user, "Previous shot: before") {
		t.Errorf("user %s", user)
	}

	// more panels than the time holds: said, not refused
	doc.Shots[1].Seconds, doc.Shots[1].Dialogue = 2, ""
	fake.answers = []string{panels, strings.ReplaceAll(strings.ReplaceAll(good, "00:02", "00:01"), "00:04.0", "00:01.5")}
	if res, err = w.ShotPromptResult(context.Background(), doc, &doc.Shots[1], nil, false, "", false); err != nil || !strings.Contains(fmt.Sprint(res["problems"]), "一闪而过") {
		t.Errorf("%v %v", res, err)
	}
}
