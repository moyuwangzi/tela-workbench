package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseValue(t *testing.T) {
	cases := map[string]string{
		`plain`:           "plain",
		` "quoted # x" `:  "quoted # x",
		`'single'`:        "single",
		`value # comment`: "value",
		`a#b`:             "a#b",
	}
	for in, want := range cases {
		if got := parseValue(in); got != want {
			t.Errorf("parseValue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoadLocalEnvNeverOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local.env")
	os.WriteFile(path, []byte("WB_TEST_A=from_file\nexport WB_TEST_B=\"$WB_TEST_A/x\"\n# WB_TEST_C=no\n"), 0o644)
	t.Setenv("WB_TEST_A", "from_env")
	os.Unsetenv("WB_TEST_B")
	t.Cleanup(func() { os.Unsetenv("WB_TEST_B") })
	if err := LoadLocalEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("WB_TEST_A"); got != "from_env" {
		t.Errorf("WB_TEST_A = %q", got)
	}
	if got := os.Getenv("WB_TEST_B"); got != "from_env/x" {
		t.Errorf("WB_TEST_B = %q", got)
	}
	if _, set := os.LookupEnv("WB_TEST_C"); set {
		t.Error("comment line was applied")
	}
}

func TestCPUCount(t *testing.T) {
	for in, want := range map[string]int{"": 0, "0-3": 4, "0-3,6": 5, "1,2, 5-6": 4} {
		if got := CPUCount(in); got != want {
			t.Errorf("CPUCount(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestHostOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://jupyter.example.org/user/x/proxy/7860/": "jupyter.example.org",
		"http://127.0.0.1:7860/":                         "127.0.0.1",
		"example.org:8080":                               "example.org",
	} {
		if got := HostOf(in); got != want {
			t.Errorf("HostOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// tela (or a TELA_WRAPPER) gets what Load decided, so it and the runner agree on the binary, image and models
func TestTelaEnv(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TELA_BIN", "/opt/tela/bin/tela")
	t.Setenv("TELA_CONTAINER", "off")
	t.Setenv("TELA_SIF", filepath.Join(root, "x.sif"))
	t.Setenv("TELA_MODELS", "~/models")
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range c.TelaEnv() {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v // the later entry wins, as in exec
	}
	home, _ := os.UserHomeDir()
	want := map[string]string{"TELA_BIN": "/opt/tela/bin/tela", "TELA_CONTAINER": "off", "TELA_SIF": filepath.Join(root, "x.sif"),
		"TELA_MODELS": filepath.Join(home, "models")}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// tela runs directly, inside the Apptainer image, or through TELA_WRAPPER; TelaProblem names what is missing
func TestTelaCommand(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "tela")
	t.Setenv("TELA_BIN", bin)
	t.Setenv("TELA_MODELS", "/m")
	t.Setenv("TELA_SIF", filepath.Join(root, "t.sif"))
	t.Setenv("TELA_WRAPPER", "")
	t.Setenv("TELA_CONTAINER", "off")
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.TelaCommand("serve", "-x"), " "); got != bin+" serve -x" {
		t.Errorf("direct: %q", got)
	}
	if p := c.TelaProblem(); !strings.Contains(p, "没找到 tela") {
		t.Errorf("missing binary: %q", p)
	}
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	if p := c.TelaProblem(); p != "" {
		t.Errorf("binary there: %q", p)
	}
	c.Container = true
	c.ComfyEnv = "off"
	// the temporary install is outside the home folder: its works folder and var/ are mounted too
	own := " -B " + c.Outputs + " -B " + c.Var
	want := "apptainer exec --nv -B /m --env TELA_MODELS=/m" + own + " --env COMFYUI_MODELS=off " + c.SIF + " " + bin + " render"
	if got := strings.Join(c.TelaCommand("render"), " "); got != want {
		t.Errorf("container: %q", got)
	}
	comfy := filepath.Join(t.TempDir(), "ComfyUI")
	os.MkdirAll(filepath.Join(comfy, "models", "loras"), 0o755)
	c.ComfyEnv = comfy // a ComfyUI folder: its models/ is meant
	want = "apptainer exec --nv -B /m --env TELA_MODELS=/m -B " + comfy + "/models" + own + " --env COMFYUI_MODELS=" + comfy + "/models " + c.SIF + " " + bin + " render"
	if got := strings.Join(c.TelaCommand("render"), " "); got != want {
		t.Errorf("container with ComfyUI: %q", got)
	}
	if env := strings.Join(c.TelaVars(), " "); !strings.Contains(env, "COMFYUI_MODELS="+comfy+"/models") {
		t.Errorf("tela env: %q", env)
	}
	c.ComfySetting = func() string { return "off" } // the page turns it off
	if env := strings.Join(c.TelaVars(), " "); !strings.Contains(env, "COMFYUI_MODELS=off") {
		t.Errorf("tela env, off in the page: %q", env)
	}
	c.ComfySetting, c.ComfyEnv = nil, "off"
	c.TelaWrapper = "/w.sh"
	if got := strings.Join(c.TelaCommand("serve"), " "); got != "/w.sh serve" || c.TelaProblem() != "" {
		t.Errorf("wrapper: %q", got)
	}
}

// a checkout keeps its data next to bin/; a downloaded binary in ~/TelaWorkbench; WORKBENCH_ROOT wins
func TestDefaultRoot(t *testing.T) {
	t.Setenv("WORKBENCH_ROOT", "~/elsewhere")
	home, _ := os.UserHomeDir()
	if got := DefaultRoot(); got != filepath.Join(home, "elsewhere") {
		t.Errorf("WORKBENCH_ROOT: %q", got)
	}
	t.Setenv("WORKBENCH_ROOT", "")
	if got := DefaultRoot(); got != filepath.Join(home, "TelaWorkbench") { // the test binary is not in a bin/
		t.Errorf("downloaded binary: %q", got)
	}
}

func TestLivePort(t *testing.T) {
	t.Setenv("WORKBENCH_PORT", "7999")
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.LivePort() != 7999 {
		t.Errorf("no port file: %d", c.LivePort())
	}
	os.WriteFile(c.PortFile(), []byte("8123\n"), 0o644)
	if c.LivePort() != 8123 {
		t.Errorf("port file: %d", c.LivePort())
	}
}

func TestContainerBinds(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	t.Setenv("TELA_MODELS", "/m")
	inst := filepath.Join(home, "TelaWorkbench")
	c, err := Load(inst)
	if err != nil {
		t.Fatal(err)
	}
	if b := c.ContainerBinds(); len(b) != 0 {
		t.Errorf("all in the home folder: %v", b)
	}
	works := filepath.Join(root, "data", "works")
	c.UseOutputs(works) // 设置 › 作品文件夹, outside the home folder
	if b := c.ContainerBinds(); len(b) != 1 || b[0] != works {
		t.Errorf("works elsewhere: %v", b)
	}
	c.Outputs = filepath.Join(root, "gone")
	if b := c.ContainerBinds(); len(b) != 0 {
		t.Errorf("a missing folder is not mounted: %v", b)
	}

}
