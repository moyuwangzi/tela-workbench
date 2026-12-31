package prompts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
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
