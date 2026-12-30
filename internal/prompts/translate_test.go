package prompts

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestTranslate(t *testing.T) {
	en := "integrated_multimodal_description: [Shot 1] <Picture 1> a woman says <d>[Chinese] 走吧。</d>"
	fake := &fakeLLM{norm: func(s string) string { return s }, answers: []string{
		"```\nintegrated_multimodal_description: [Shot 1] <Picture 1> 一个女人说 <d>[Chinese] 走吧。</d>\n```",
		"一个女人说话", "She says", "```\n```"}}
	w := &Writer{LLM: fake}
	run := func(text, to, ref string) (map[string]any, string, string) {
		t.Helper()
		res, err := w.Translate(context.Background(), text, to, ref)
		if err != nil {
			t.Fatal(err)
		}
		call := fake.calls[len(fake.calls)-1]
		return res, call["system"].(string), call["parts"].([]map[string]any)[0]["text"].(string)
	}
	res, system, user := run(en, "zh", "")
	if res["text"] != strings.Replace(en, "a woman says", "一个女人说", 1) || len(res["missing"].([]string)) != 0 {
		t.Errorf("zh: %v", res)
	}
	if !strings.Contains(system, "into Simplified Chinese") || user != en {
		t.Errorf("zh asked: %q / %q", system, user)
	}
	// a language in the user's own words; labels the answer lost are listed
	res, system, _ = run(en, "日本語", "ignored")
	want := []string{"integrated_multimodal_description:", "[Shot 1]", "<Picture 1>", "<d>[Chinese] 走吧。</d>"}
	if !reflect.DeepEqual(res["missing"], want) || !strings.Contains(system, "into 日本語") || strings.Contains(system, "ENGLISH ORIGINAL") {
		t.Errorf("own language: %v", res)
	}
	// back to English: the original goes along so untouched parts keep their wording
	_, system, user = run("她说", "en", "He says")
	if !strings.Contains(system, "reuse the original English wording") || !strings.Contains(user, "He says") || !strings.HasSuffix(user, "她说") {
		t.Errorf("back: %q", user)
	}
	if _, err := w.Translate(context.Background(), "x", "en", ""); err == nil {
		t.Error("an empty answer must fail")
	}
}
