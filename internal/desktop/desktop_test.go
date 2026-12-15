//go:build !windows

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExecArg(t *testing.T) {
	for in, want := range map[string]string{
		"/home/a/workbench":   `"/home/a/workbench"`,
		"/home/a b/workbench": `"/home/a b/workbench"`,
		`/x/$HOME/"q"/100%/w`: `"/x/\\$HOME/\\"q\\"/100%%/w"`,
		`/x/back\slash/w`:     `"/x/back\\\\slash/w"`,
	} {
		if got := execArg(in); got != want {
			t.Errorf("execArg(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestEntry(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("PATH", "") // no xdg-user-dir, gio, update-desktop-database
	t.Setenv("HOME", t.TempDir())
	if EntryExe() != "" {
		t.Fatal("no entry yet")
	}
	files, err := InstallEntry("/opt/tela studio/workbench", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[1] != filepath.Join(data, "applications", "tela-workbench.desktop") {
		t.Fatalf("files: %v", files)
	}
	b, _ := os.ReadFile(EntryPath())
	text := string(b)
	for _, want := range []string{"Exec=\"/opt/tela studio/workbench\"\n", "Exec=\"/opt/tela studio/workbench\" quit\n",
		"Icon=" + IconPath() + "\n", "Name[en]=Tela Studio\n", "Actions=stop;\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("entry lacks %q", want)
		}
	}
	if !EntryCurrent("/opt/tela studio/workbench") || EntryCurrent("/elsewhere/workbench") {
		t.Error("EntryCurrent")
	}
	if icon, _ := os.ReadFile(IconPath()); string(icon) != string(IconSVG) {
		t.Error("icon not written")
	}
	if gone := RemoveEntry(); len(gone) != 2 || EntryExe() != "" {
		t.Errorf("removed %v", gone)
	}
}

func TestLanguage(t *testing.T) {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANGUAGE"} {
		t.Setenv(k, "")
	}
	cases := map[string]string{"zh_CN.UTF-8": "退出", "es_ES.UTF-8": "Salir", "en_US.UTF-8": "Quit", "de_DE.UTF-8": "Quit", "C.UTF-8": "Quit"}
	for lang, want := range cases {
		t.Setenv("LANG", lang)
		if got := T("退出"); got != want {
			t.Errorf("%s: %q", lang, got)
		}
	}
	t.Setenv("LANG", "es_ES.UTF-8")
	if got := T("渲染中 %d 个，排队 %d 个", 1, 2); got != "Renderizando 1, en cola 2" {
		t.Errorf("format: %q", got)
	}
	if got := T("没有翻译的话 %s", "x"); got != "没有翻译的话 x" {
		t.Errorf("fallback: %q", got)
	}
	for zh, tr := range texts {
		if strings.Count(zh, "%") != strings.Count(tr[0], "%") || strings.Count(zh, "%") != strings.Count(tr[1], "%") {
			t.Errorf("verbs differ: %q", zh)
		}
	}
}

func TestOpenURL(t *testing.T) {
	dir := t.TempDir()
	rec := filepath.Join(dir, "opened")
	script := filepath.Join(dir, "browser.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho \"$1\" > "+rec+"\n"), 0o755)
	t.Setenv("WORKBENCH_BROWSER", script)
	if err := OpenURL("http://127.0.0.1:7860/"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if b, err := os.ReadFile(rec); err == nil && strings.TrimSpace(string(b)) == "http://127.0.0.1:7860/" {
			return
		}
		sleep()
	}
	t.Error("browser command not run with the URL")
}

func sleep() { <-time.After(50 * time.Millisecond) }
