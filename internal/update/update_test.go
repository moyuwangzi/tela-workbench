package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersions(t *testing.T) {
	for _, s := range []string{"dev", "ba76cfe-dirty", "v1.2.3-4-gabc1234", "v1.2.3-dirty", "1.2.3", "v1.2"} {
		if _, ok := ParseVersion(s); ok {
			t.Errorf("%s parsed as a release", s)
		}
	}
	order := []string{"v0.9.9", "v1.0.0-rc.1", "v1.0.0-rc.2", "v1.0.0", "v1.0.1", "v1.2.0", "v1.10.0", "v2.0.0"}
	for i := 0; i+1 < len(order); i++ {
		if !Newer(order[i+1], order[i]) || Newer(order[i], order[i+1]) {
			t.Errorf("%s vs %s", order[i], order[i+1])
		}
	}
	if Newer("v1.0.0", "v1.0.0") || Newer("v2.0.0", "dev") {
		t.Error("same version, or a source build, is never offered an update")
	}
}

func script(version string) []byte { return []byte("#!/bin/sh\necho " + version + "\n") }

func pkg(t *testing.T, version string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string][]byte{"tela-workbench/README.md": []byte("readme"), "tela-workbench/workbench": script(version)} {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write(body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// fakeGitHub serves one release whose package holds a program reporting `reports`
func fakeGitHub(t *testing.T, tag, reports string, badSum bool) {
	archive := pkg(t, reports)
	sum := sha256.Sum256(archive)
	hexsum := hex.EncodeToString(sum[:])
	if badSum {
		hexsum = strings.Repeat("0", 64)
	}
	name := PackageName(tag)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			if tag == "" {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "name": tag, "body": "notes", "html_url": "https://example.org/r",
				"assets": []map[string]any{
					{"name": name, "browser_download_url": srv.URL + "/dl/" + name, "size": len(archive)},
					{"name": "SHA256SUMS", "browser_download_url": srv.URL + "/dl/SHA256SUMS", "size": 100},
				}})
		case "/dl/" + name:
			w.Write(archive)
		case "/dl/SHA256SUMS":
			w.Write([]byte(hexsum + "  " + name + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := API
	API = srv.URL
	t.Cleanup(func() { API = old })
}

func run(t *testing.T, exe string) string {
	out, err := exec.Command(exe, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func install(t *testing.T) (string, func() (*Release, error)) {
	exe := filepath.Join(t.TempDir(), "workbench")
	os.WriteFile(exe, script("v0.0.1"), 0o755)
	return exe, func() (*Release, error) { return Latest(context.Background(), http.DefaultClient, "test") }
}

func TestInstallAndRollback(t *testing.T) {
	fakeGitHub(t, "v0.0.2", "v0.0.2", false)
	exe, latest := install(t)
	rel, err := latest()
	if err != nil || rel == nil || rel.Tag != "v0.0.2" || rel.Notes != "notes" {
		t.Fatalf("%+v %v", rel, err)
	}
	if p := Problem(rel, "v0.0.1", exe); p != "" {
		t.Fatal(p)
	}
	if p := Problem(rel, "ba76cfe-dirty", exe); !strings.Contains(p, "源码") {
		t.Errorf("source build: %q", p)
	}
	var last int64
	if err := Install(context.Background(), http.DefaultClient, rel, exe, "test", func(d, _ int64) { last = d }); err != nil {
		t.Fatal(err)
	}
	if run(t, exe) != "v0.0.2" || OldVersion(exe) != "v0.0.1" || last == 0 {
		t.Errorf("after install: %s, old %s, progress %d", run(t, exe), OldVersion(exe), last)
	}
	entries, _ := os.ReadDir(filepath.Dir(exe))
	if len(entries) != 2 {
		t.Errorf("left files: %v", entries)
	}
	if err := Rollback(exe); err != nil || run(t, exe) != "v0.0.1" || OldVersion(exe) != "v0.0.2" {
		t.Errorf("rollback: %v %s", err, run(t, exe))
	}
}

func TestInstallRefused(t *testing.T) {
	for _, c := range []struct {
		name, reports string
		bad           bool
		want          string
	}{{"bad checksum", "v0.0.2", true, "sha256"}, {"wrong version inside", "v0.0.9", false, "v0.0.9"}} {
		t.Run(c.name, func(t *testing.T) {
			fakeGitHub(t, "v0.0.2", c.reports, c.bad)
			exe, latest := install(t)
			rel, _ := latest()
			err := Install(context.Background(), http.DefaultClient, rel, exe, "test", nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v", err)
			}
			entries, _ := os.ReadDir(filepath.Dir(exe))
			if run(t, exe) != "v0.0.1" || len(entries) != 1 {
				t.Errorf("changed something: %s %v", run(t, exe), entries)
			}
		})
	}
}

func TestNoRelease(t *testing.T) {
	fakeGitHub(t, "", "", false)
	_, latest := install(t)
	if rel, err := latest(); rel != nil || err != nil {
		t.Errorf("%+v %v", rel, err)
	}
	if err := Rollback(filepath.Join(t.TempDir(), "workbench")); err == nil {
		t.Error("rollback without an old version")
	}
}
