package checkup

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
)

// DiagInput is what goes into the diagnostics zip. Nothing secret: no API keys or tokens (only whether
// they are set), no prompts or file contents, the home folder shown as ~.
type DiagInput struct {
	Version   string
	Report    Report
	DoctorRaw []byte
	Engine    any              // the slot settings
	LLM       any              // the providers as the page sees them (keys never leave the server)
	Jobs      []map[string]any // recent jobs: recipe, status, error, times (no prompt, no inputs)
	Cfg       *config.Config
	Logs      map[string]string // name in the zip → log file
}

// LogLines is how much of each log goes in.
const LogLines = 1500

func redactor() func(string) string {
	home, _ := os.UserHomeDir()
	if home == "" || home == "/" {
		return func(s string) string { return s }
	}
	return func(s string) string { return strings.ReplaceAll(s, home, "~") }
}

func originOnly(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return ""
	}
	return p.Scheme + "://" + p.Host + "/…"
}

func tailFile(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n") + "\n"
}

// WriteDiagnostics writes the zip.
func WriteDiagnostics(w io.Writer, in DiagInput) error {
	red := redactor()
	z := zip.NewWriter(w)
	put := func(name, text string) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, red(text))
		return err
	}
	putJSON := func(name string, v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		return put(name, string(b)+"\n")
	}
	c := in.Cfg
	kernel, _ := os.ReadFile("/proc/version")
	set := func(s string) string {
		if s != "" {
			return "set"
		}
		return "not set"
	}
	system := fmt.Sprintf(`workbench %s (%s/%s, %s)
time      %s
kernel    %s
data      %s
models    %s
tela      %s (container: %v, image %s)
ffmpeg    %s
ports     web %d, tela %d
cpus      tela %q, helpers %q
memory    guard %d bytes, session limit %d, total %d
public    %s
tokens    HF_TOKEN %s, CIVITAI_TOKEN %s
llama     %s
`, in.Version, runtime.GOOS, runtime.GOARCH, runtime.Version(), time.Now().Format(time.RFC3339), strings.TrimSpace(string(kernel)),
		c.Root, c.Models, c.TelaBin, c.Container, c.SIF, c.FFmpegDir, c.Port, c.TelaPort, c.TelaCPUs, c.CPUs,
		c.MemLimitBytes, sessionLimit(), totalRAM(), originOnly(c.PublicURL), set(c.HFToken), set(c.CivitaiToken), c.LlamaURL)
	steps := []error{
		put("README.txt", "Tela 片场 diagnostics: versions, settings without keys, the check-up, recent job errors and log tails.\n"+
			"No API keys, no tokens, no prompts, no pictures or videos. The home folder is written as ~.\n"),
		put("system.txt", system),
		putJSON("checkup.json", in.Report),
		putJSON("engine.json", in.Engine),
		putJSON("ai-providers.json", in.LLM),
		putJSON("jobs.json", in.Jobs),
	}
	if len(in.DoctorRaw) > 0 {
		steps = append(steps, put("tela-doctor.json", string(in.DoctorRaw)))
	}
	for name, path := range in.Logs {
		if t := tailFile(path, LogLines); t != "" {
			steps = append(steps, put("logs/"+name, t))
		}
	}
	for _, err := range steps {
		if err != nil {
			return err
		}
	}
	return z.Close()
}
