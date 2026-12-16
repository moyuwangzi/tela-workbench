// Package update replaces the workbench binary with the latest GitHub release: look up the release, compare
// versions, download the package for this machine, check it against the release's SHA256SUMS, unpack the
// program next to the running one, check that it runs and is the version expected, then swap it in. The old
// program stays as <exe>.old, for Rollback.
package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Where releases come from (variables: tests and WORKBENCH_UPDATE_API point them elsewhere).
var (
	API  = "https://api.github.com"
	Repo = "moyuwangzi/tela-workbench"
)

// Asset is a file of a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// Release is a published version.
type Release struct {
	Tag       string  `json:"tag"`
	Name      string  `json:"name"`
	Notes     string  `json:"notes"`
	URL       string  `json:"url"` // the release's page
	Published string  `json:"published"`
	Assets    []Asset `json:"assets"`
}

// Latest fetches the newest release (nil, nil when the project has none yet).
func Latest(ctx context.Context, client *http.Client, userAgent string) (*Release, error) {
	return LatestOf(ctx, client, userAgent, Repo)
}

// LatestOf is the latest release of another repository (owner/name), nil when it has none.
func LatestOf(ctx context.Context, client *http.Client, userAgent, repo string) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(API, "/")+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上 GitHub：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回了 %s", res.Status)
	}
	var raw struct {
		Tag       string `json:"tag_name"`
		Name      string `json:"name"`
		Body      string `json:"body"`
		HTMLURL   string `json:"html_url"`
		Published string `json:"published_at"`
		Assets    []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("GitHub 的回复看不懂：%w", err)
	}
	r := &Release{Tag: raw.Tag, Name: raw.Name, Notes: raw.Body, URL: raw.HTMLURL, Published: raw.Published}
	for _, a := range raw.Assets {
		r.Assets = append(r.Assets, Asset{Name: a.Name, URL: a.URL, Size: a.Size})
	}
	return r, nil
}

// ---------------------------------------------------------------- versions

// Version is a release version, v1.2.3 or v1.2.3-rc.1.
type Version struct {
	Major, Minor, Patch int
	Pre                 string
}

// a release tag; not `git describe` past a tag (v1.2.3-4-gabcdef) or a changed tree (-dirty)
var reVersion = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.]+))?$`)
var reDescribe = regexp.MustCompile(`-\d+-g[0-9a-f]+(-dirty)?$|-dirty$`)

// ParseVersion reads a release version; ok is false for a build from source (a commit, "dev", -dirty).
func ParseVersion(s string) (v Version, ok bool) {
	if reDescribe.MatchString(s) {
		return v, false
	}
	m := reVersion.FindStringSubmatch(s)
	if m == nil {
		return v, false
	}
	v.Major, _ = strconv.Atoi(m[1])
	v.Minor, _ = strconv.Atoi(m[2])
	v.Patch, _ = strconv.Atoi(m[3])
	v.Pre = m[4]
	return v, true
}

// Less: a is older than b. A pre-release is older than its release; pre-releases compare as text.
func Less(a, b Version) bool {
	if a.Major != b.Major {
		return a.Major < b.Major
	}
	if a.Minor != b.Minor {
		return a.Minor < b.Minor
	}
	if a.Patch != b.Patch {
		return a.Patch < b.Patch
	}
	switch {
	case a.Pre == b.Pre:
		return false
	case a.Pre == "":
		return false
	case b.Pre == "":
		return true
	}
	return a.Pre < b.Pre
}

// Newer: the release tag is a newer version than current (false when either is not a release version).
func Newer(tag, current string) bool {
	t, ok1 := ParseVersion(tag)
	c, ok2 := ParseVersion(current)
	return ok1 && ok2 && Less(c, t)
}

// ---------------------------------------------------------------- the package

// PackageName is the release file for this machine.
func PackageName(tag string) string {
	if runtime.GOOS == "windows" {
		return "tela-workbench-" + tag + "-windows-" + runtime.GOARCH + ".zip"
	}
	return "tela-workbench-" + tag + "-linux-" + runtime.GOARCH + ".tar.gz"
}

// platform names this machine in messages (linux-amd64, windows-amd64).
func platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// Package returns the release's package for this machine and its checksum list (nil when missing).
func (r *Release) Package() (pkg, sums *Asset) {
	for i := range r.Assets {
		switch r.Assets[i].Name {
		case PackageName(r.Tag):
			pkg = &r.Assets[i]
		case "SHA256SUMS":
			sums = &r.Assets[i]
		}
	}
	return pkg, sums
}

// Writable says why the program cannot be replaced in place ("" = it can).
func Writable(exe string) string {
	dir := filepath.Dir(exe)
	f, err := os.CreateTemp(dir, ".workbench-update-*")
	if err != nil {
		return fmt.Sprintf("程序所在的文件夹 %s 不能写：把整个文件夹放到自己的目录里（比如 ~/tela-workbench），或者手动下载新版本替换", dir)
	}
	f.Close()
	os.Remove(f.Name())
	return ""
}

// Problem says why this install cannot update itself to rel ("" = it can).
func Problem(rel *Release, current, exe string) string {
	if _, ok := ParseVersion(current); !ok {
		return fmt.Sprintf("这是从源码构建的版本（%s）：用 git pull 和 make build 更新", current)
	}
	if pkg, sums := rel.Package(); pkg == nil || sums == nil {
		return fmt.Sprintf("%s 没有这台电脑（%s）能用的程序包", rel.Tag, platform())
	}
	if exe == "" {
		return "找不到正在运行的程序文件"
	}
	return Writable(exe)
}

type counter struct {
	w           io.Writer
	done, total int64
	progress    func(done, total int64)
	last        time.Time
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.done += int64(n)
	if c.progress != nil && (time.Since(c.last) > 300*time.Millisecond || c.done == c.total) {
		c.last = time.Now()
		c.progress(c.done, c.total)
	}
	return n, err
}

func get(ctx context.Context, client *http.Client, url, userAgent string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s：%s", filepath.Base(url), res.Status)
	}
	return res, nil
}

// Install puts rel's program in exe's place, keeping the running one as exe.old. Nothing changes when any
// step fails. The processes still run the old program until they are restarted.
func Install(ctx context.Context, client *http.Client, rel *Release, exe, userAgent string, progress func(done, total int64)) error {
	pkg, sums := rel.Package()
	if pkg == nil || sums == nil {
		return fmt.Errorf("%s 没有这台电脑（%s）能用的程序包", rel.Tag, platform())
	}
	// the checksum the release lists for the package
	res, err := get(ctx, client, sums.URL, userAgent)
	if err != nil {
		return err
	}
	text, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	if err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(text), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == pkg.Name {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return fmt.Errorf("SHA256SUMS 里没有 %s", pkg.Name)
	}

	// the package, next to the program (same file system: the final rename cannot fail on a cross-device move)
	tmp := exe + ".download"
	defer os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	res, err = get(ctx, client, pkg.URL, userAgent)
	if err != nil {
		f.Close()
		return err
	}
	h := sha256.New()
	total := res.ContentLength
	if total <= 0 {
		total = pkg.Size
	}
	_, err = io.Copy(&counter{w: io.MultiWriter(f, h), total: total, progress: progress}, res.Body)
	res.Body.Close()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("下载 %s 没有完成：%w", pkg.Name, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s 的 sha256 不对（下载坏了？）：%s，应该是 %s", pkg.Name, got, want)
	}

	// the program out of the package
	newExe := exe + ".new"
	defer os.Remove(newExe)
	if err := unpack(tmp, newExe); err != nil {
		return err
	}
	ctx2, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx2, newExe, "version").Output()
	if err != nil {
		return fmt.Errorf("新版本的程序运行不了：%v", err)
	}
	if v := strings.TrimSpace(string(out)); v != rel.Tag {
		return fmt.Errorf("新程序报告的版本是 %s，不是 %s", v, rel.Tag)
	}

	return swap(newExe, exe, exe+".old")
}

// swap puts next in exe's place and keeps exe as old.
func swap(next, exe, old string) error {
	os.Remove(old)
	if runtime.GOOS == "windows" {
		// a running program cannot be replaced or deleted on Windows, but it can be renamed
		if err := os.Rename(exe, old); err != nil {
			return fmt.Errorf("保留旧版本失败：%w", err)
		}
		if err := os.Rename(next, exe); err != nil {
			os.Rename(old, exe)
			return fmt.Errorf("替换程序失败：%w", err)
		}
		return nil
	}
	// keep the running program as old (a hard link: no moment without exe), then rename over it
	if err := os.Link(exe, old); err != nil {
		if err := copyFile(exe, old); err != nil {
			return fmt.Errorf("保留旧版本失败：%w", err)
		}
	}
	if err := os.Rename(next, exe); err != nil {
		return fmt.Errorf("替换程序失败：%w", err)
	}
	return nil
}

func unpack(archive, dest string) error {
	if runtime.GOOS == "windows" {
		return unpackZip(archive, dest)
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("程序包坏了：%w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("程序包里没有 workbench")
		}
		if err != nil {
			return fmt.Errorf("程序包坏了：%w", err)
		}
		if h.Typeflag != tar.TypeReg || h.Name != "tela-workbench/workbench" {
			continue
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(tr, 512<<20))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		return err
	}
}

func unpackZip(archive, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("程序包坏了：%w", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "tela-workbench/workbench.exe" {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return fmt.Errorf("程序包坏了：%w", err)
		}
		defer in.Close()
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(in, 512<<20))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		return err
	}
	return errors.New("程序包里没有 workbench")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Rollback puts exe.old back in exe's place (the current program becomes exe.old, so it can be undone).
func Rollback(exe string) error {
	old := exe + ".old"
	if _, err := os.Stat(old); err != nil {
		return errors.New("没有旧版本可以退回（只保留更新前的上一个版本）")
	}
	back := exe + ".back"
	os.Remove(back)
	if err := os.Rename(old, back); err != nil {
		return err
	}
	if err := swap(back, exe, old); err != nil {
		os.Rename(back, old)
		return err
	}
	return nil
}

// OldVersion is the version of exe.old ("" when there is none).
func OldVersion(exe string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe+".old", "version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
