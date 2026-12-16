package web

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
)

// The folder browser behind 「浏览…」: a page cannot learn a folder's path from the browser's own picker,
// so the workbench lists the folders itself. It only ever answers on 127.0.0.1 (main.go), and it lists
// folder names only, never files.

type dirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Models bool   `json:"models"` // a ComfyUI models folder, or a folder that holds one (models/, ComfyUI/models/)
}

type dirPlace struct {
	Kind  string `json:"kind"` // home (the page names it), dir, root, drive
	Label string `json:"label"`
	Path  string `json:"path"`
}

// dirsMarkLimit: past this many subfolders the ComfyUI marks are skipped (each costs a few stats).
const dirsMarkLimit = 400

// dirsListLimit caps one listing (a folder with tens of thousands of subfolders is not where models live).
const dirsListLimit = 3000

// browseDirs: GET /api/fs/dirs?path=<folder>&hidden=1 — the folder's subfolders, its parent ("" at the
// top), whether it is itself usable as a ComfyUI models folder, and a few places to jump to. With no
// path it starts at the home folder; on Windows "" past a drive's root lists the drives.
func (s *Server) browseDirs(r *http.Request) (any, error) {
	q := r.URL.Query()
	p := strings.TrimSpace(q.Get("path"))
	hidden := q.Get("hidden") == "1"
	places := dirPlaces()
	if p == "" && runtime.GOOS == "windows" && q.Has("path") {
		return map[string]any{"path": "", "parent": "", "up": false, "models": false, "dirs": drives(), "places": places, "more": false}, nil
	}
	if p == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = string(filepath.Separator)
		}
		p = home
	}
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), string(filepath.Separator)))
		}
	}
	if runtime.GOOS == "windows" && len(p) == 2 && p[1] == ':' {
		p += `\` // "D:" alone means the current folder on D:, not its root
	}
	if !filepath.IsAbs(p) {
		return nil, invalid("请填完整的路径，比如 /home/me/ComfyUI 或 D:\\ComfyUI")
	}
	p = filepath.Clean(p)
	ents, err := os.ReadDir(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, invalid("没有这个文件夹：%s", p)
	case errors.Is(err, fs.ErrPermission):
		return nil, invalid("没有权限打开 %s", p)
	case err != nil:
		if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
			return nil, invalid("%s 不是文件夹", p)
		}
		return nil, invalid("打不开 %s：%v", p, err)
	}
	dirs := []dirEntry{}
	more := false
	for _, e := range ents {
		name := e.Name()
		if !hidden && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$")) {
			continue
		}
		full := filepath.Join(p, name)
		if !e.IsDir() {
			if e.Type()&fs.ModeSymlink == 0 {
				continue
			}
			if st, err := os.Stat(full); err != nil || !st.IsDir() { // a link to a folder counts
				continue
			}
		}
		if len(dirs) == dirsListLimit {
			more = true
			break
		}
		dirs = append(dirs, dirEntry{Name: name, Path: full})
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	if len(dirs) <= dirsMarkLimit {
		for i := range dirs {
			_, dirs[i].Models = modeldirs.Normalize(dirs[i].Path)
		}
	}
	_, here := modeldirs.Normalize(p)
	parent := parentDir(p)
	up := parent != "" || runtime.GOOS == "windows" // above a drive's root: the list of drives
	return map[string]any{"path": p, "parent": parent, "up": up, "models": here, "dirs": dirs, "places": places, "more": more}, nil
}

// parentDir is the folder above p: "" at the top (on Windows that leads to the list of drives).
func parentDir(p string) string {
	up := filepath.Dir(p)
	if up == p {
		return ""
	}
	return up
}

// dirPlaces: the home folder, ComfyUI where tela looks for it by itself, the desktop; on Linux the top of
// the disk, on Windows the drives.
func dirPlaces() []dirPlace {
	var out []dirPlace
	home, err := os.UserHomeDir()
	if err == nil {
		out = append(out, dirPlace{Kind: "home", Label: filepath.Base(home), Path: home})
		for _, c := range []string{filepath.Join(home, "ComfyUI"), filepath.Join(home, "Documents", "ComfyUI"), filepath.Join(home, "Desktop")} {
			if st, err := os.Stat(c); err == nil && st.IsDir() {
				out = append(out, dirPlace{Kind: "dir", Label: filepath.Base(c), Path: c})
			}
		}
	}
	if runtime.GOOS == "windows" {
		for _, d := range drives() {
			out = append(out, dirPlace{Kind: "drive", Label: d.Name, Path: d.Path})
		}
	} else {
		out = append(out, dirPlace{Kind: "root", Label: "/", Path: "/"})
	}
	return out
}

// drives lists the Windows drive letters that answer (none elsewhere).
func drives() []dirEntry {
	out := []dirEntry{}
	if runtime.GOOS != "windows" {
		return out
	}
	for c := 'C'; c <= 'Z'; c++ {
		root := string(c) + `:\`
		if _, err := os.Stat(root); err == nil {
			out = append(out, dirEntry{Name: string(c) + ":", Path: root})
		}
	}
	return out
}
