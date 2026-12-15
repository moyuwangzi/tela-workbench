// Package guides downloads MiniMax's official prompt-writing material into var/prompt_guides/ (it is not
// redistributed with this project: the H3 skill's repository declares no license, the H3-Image-PE prompts are
// under the MiniMax-H3-Image Community License). The web process fetches what is missing at start-up;
// `workbench fetch-guides` does it by hand.
package guides

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Where the files come from (variables so tests can point them at a local server).
var (
	SkillBase = "https://raw.githubusercontent.com/MiniMax-AI/MiniMax-H3/main/skills/h3-prompt-writing"
	PEBase    = "https://huggingface.co/MiniMaxAI/MiniMax-H3-Image-PE/resolve/main"
)

var skillFiles = []string{"SKILL.md", "references/base-en.txt", "references/ref-en.txt"}

// peFiles are checked against the sha256 in the repository's prompt/manifest.json.
var peFiles = []string{"prompt/t2i/system_prompt.txt", "prompt/t2i/task_prompt.txt", "prompt/t2i/request_params.json",
	"prompt/edit/task_prompt.txt"}

// localName is where a file is kept: skill files flat, PE files under h3_image_pe/ as t2i_system_prompt.txt …
func localName(dest, remote string, pe bool) string {
	if pe {
		return filepath.Join(dest, "h3_image_pe", strings.ReplaceAll(strings.TrimPrefix(remote, "prompt/"), "/", "_"))
	}
	return filepath.Join(dest, filepath.Base(remote))
}

// Missing reports whether any of the files is not there yet.
func Missing(dest string) bool {
	for _, f := range skillFiles {
		if !isFile(localName(dest, f, false)) {
			return true
		}
	}
	for _, f := range append([]string{"prompt/manifest.json"}, peFiles...) {
		if !isFile(localName(dest, f, true)) {
			return true
		}
	}
	return false
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// save writes through a .part file, so a cut download never looks complete.
func save(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".part", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".part", path)
}

// Fetch downloads every file into dest and returns the paths written. It stops at the first failure; files
// already written stay (they are complete).
func Fetch(ctx context.Context, client *http.Client, dest string) ([]string, error) {
	var done []string
	for _, f := range skillFiles {
		b, err := get(ctx, client, SkillBase+"/"+f)
		if err != nil {
			return done, err
		}
		p := localName(dest, f, false)
		if err := save(p, b); err != nil {
			return done, err
		}
		done = append(done, p)
	}
	mb, err := get(ctx, client, PEBase+"/prompt/manifest.json")
	if err != nil {
		return done, err
	}
	var manifest map[string]struct {
		Files map[string]struct {
			SHA256 string `json:"sha256"`
		} `json:"files"`
	}
	if err := json.Unmarshal(mb, &manifest); err != nil {
		return done, fmt.Errorf("prompt/manifest.json: %w", err)
	}
	for _, f := range peFiles {
		b, err := get(ctx, client, PEBase+"/"+f)
		if err != nil {
			return done, err
		}
		sum := sha256.Sum256(b)
		if want := manifest[strings.Split(f, "/")[1]].Files[f].SHA256; want == "" || want != hex.EncodeToString(sum[:]) {
			return done, fmt.Errorf("%s: sha256 does not match prompt/manifest.json", f)
		}
		p := localName(dest, f, true)
		if err := save(p, b); err != nil {
			return done, err
		}
		done = append(done, p)
	}
	p := localName(dest, "prompt/manifest.json", true) // last: its presence means the set is complete
	if err := save(p, mb); err != nil {
		return done, err
	}
	return append(done, p), nil
}
