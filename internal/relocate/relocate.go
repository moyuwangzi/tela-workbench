// Package relocate moves the works folder (outputs/) somewhere else, in one of two ways:
//
//   - Move: every file really goes to the new folder (a rename on the same disk, a copy then a delete
//     across disks). The old folder ends up empty.
//   - Link: the files stay where they are; the new folder gets a symbolic link to each. New works are
//     written to the new folder. The old folder has to stay.
//
// Either way it is all or nothing: a failure part way undoes what was done, so the works are always in
// exactly one usable place. The caller switches the setting only after Prepare succeeds, then calls
// Finish to clear what the old folder no longer needs (the copied originals, links into the new folder).
package relocate

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Mode is how the works get to the new folder.
type Mode string

const (
	Move Mode = "move"
	Link Mode = "link"
)

// Plan is what moving from one folder to another involves.
type Plan struct {
	From, To string
	Entries  []Entry
	Files    int   // files in all (a folder counts its files)
	Bytes    int64 // their size (a link counts what it points to)
	Free     int64 // space left where To is (-1 unknown)

	steps []done // what Prepare did, for Finish
	free  func(string) int64
}

// Entry is one top-level item of the old folder.
type Entry struct {
	Name string
	Real string // the file itself: the entry, or what a link resolves to
	// Already: the entry is a link to To/Name (left by an earlier Link move): the file is there already.
	Already bool
	Files   int
	Bytes   int64
}

// Progress counts what has been done, for a page that polls.
type Progress struct {
	Files, Bytes atomic.Int64
}

// NewPlan checks that from can go to to and measures it. to must not be from, nor inside it (nor the other
// way round), and must not already hold a file of the same name as one in from.
func NewPlan(from, to string, free func(string) int64) (*Plan, error) {
	from, to = filepath.Clean(from), filepath.Clean(to)
	if !filepath.IsAbs(to) {
		return nil, userErr("请选完整的路径")
	}
	rf, rt := real(from), real(to)
	if rf == rt {
		return nil, userErr("这就是现在的作品文件夹")
	}
	if within(rt, rf) {
		return nil, userErr("新文件夹不能在现在的作品文件夹里面")
	}
	if within(rf, rt) {
		return nil, userErr("新文件夹不能是现在作品文件夹的上级")
	}
	if st, err := os.Stat(to); err == nil && !st.IsDir() {
		return nil, userErr("%s 不是文件夹", to)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, userErr("打不开 %s：%v", to, err)
	}
	if err := writable(to); err != nil {
		return nil, userErr("没法在 %s 里写文件：%v", to, err)
	}
	ents, err := os.ReadDir(from)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	p := &Plan{From: from, To: to, Free: -1, free: free}
	for _, e := range ents {
		en := Entry{Name: e.Name(), Real: filepath.Join(from, e.Name())}
		if e.Type()&fs.ModeSymlink != 0 {
			r, err := filepath.EvalSymlinks(en.Real)
			if err != nil {
				return nil, userErr("%s 是一个坏掉的软链接（指向的文件不在了），先处理它再迁移", en.Real)
			}
			en.Real = r
			en.Already = real(filepath.Join(to, en.Name)) == r
		}
		if !en.Already {
			if _, err := os.Lstat(filepath.Join(to, en.Name)); err == nil {
				return nil, userErr("新文件夹里已经有同名的 %s：选一个空文件夹", en.Name)
			}
		}
		en.Files, en.Bytes = measure(en.Real)
		p.Files += en.Files
		p.Bytes += en.Bytes
		p.Entries = append(p.Entries, en)
	}
	if free != nil {
		p.Free = free(existingParent(to))
	}
	return p, nil
}

// done is one step Prepare took, so it can be undone.
type done struct {
	kind     string // renamed, copied, linked
	src, dst string
}

// Prepare puts every work in the new folder (moved, copied or linked). On any failure it undoes all it did
// and returns the error: the old folder is as it was.
func (p *Plan) Prepare(mode Mode, prog *Progress) (err error) {
	if mode != Move && mode != Link {
		return userErr("未知的迁移方式 %s", mode)
	}
	if err := os.MkdirAll(p.To, 0o755); err != nil {
		return err
	}
	var steps []done
	defer func() {
		if err != nil {
			for i := len(steps) - 1; i >= 0; i-- {
				s := steps[i]
				switch s.kind {
				case "renamed":
					os.Rename(s.dst, s.src)
				case "copied":
					os.RemoveAll(s.dst)
				case "linked":
					os.Remove(s.dst)
				}
			}
		}
	}()
	checked := false
	for i, e := range p.Entries {
		dst := filepath.Join(p.To, e.Name)
		switch {
		case e.Already:
			// the file is in the new folder already; the link in the old one goes in Finish
		case mode == Link:
			if err := os.Symlink(e.Real, dst); err != nil {
				return linkErr(err)
			}
			steps = append(steps, done{"linked", e.Real, dst})
		case os.Rename(e.Real, dst) == nil:
			steps = append(steps, done{"renamed", e.Real, dst})
		default: // another disk: copy now, delete the original once the setting points here
			if !checked && p.free != nil { // the first copy: is there room for all that is left?
				checked = true
				var need int64
				for _, rest := range p.Entries[i:] {
					if !rest.Already {
						need += rest.Bytes
					}
				}
				if free := p.free(p.To); free >= 0 && free < need+64<<20 {
					return userErr("新位置在另一块硬盘上，要复制 %s，那里只剩 %s", size(need), size(free))
				}
			}
			if err := copyAll(e.Real, dst, prog); err != nil {
				os.RemoveAll(dst)
				return fmt.Errorf("复制 %s 失败：%w", e.Name, err)
			}
			steps = append(steps, done{"copied", e.Real, dst})
			continue // copyAll counted the bytes
		}
		prog.Files.Add(int64(e.Files))
		prog.Bytes.Add(e.Bytes)
	}
	p.steps = steps
	return nil
}

// Finish clears what the old folder no longer needs once the setting points to the new one: copied
// originals, and (after a move) links that pointed into the new folder or at a file now moved. It returns
// how many could not be removed (they are harmless, only space).
func (p *Plan) Finish(mode Mode) (left int) {
	for _, s := range p.steps {
		if s.kind == "copied" {
			if os.RemoveAll(s.src) != nil {
				left++
			}
		}
	}
	if mode == Move {
		for _, e := range p.Entries {
			old := filepath.Join(p.From, e.Name)
			if st, err := os.Lstat(old); err == nil && st.Mode()&fs.ModeSymlink != 0 {
				if os.Remove(old) != nil {
					left++
				}
			}
		}
	}
	return left
}

// RemoveWork deletes a work's file; when it is a link (left by a Link move), the file it points to too, so
// deleting a work frees its space wherever it really is.
func RemoveWork(path string) error {
	if st, err := os.Lstat(path); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		if target, err := filepath.EvalSymlinks(path); err == nil {
			os.Remove(target)
		}
	}
	return os.Remove(path)
}

func copyAll(src, dst string, prog *Progress) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if st.IsDir() {
		if err := os.MkdirAll(dst, st.Mode().Perm()|0o700); err != nil {
			return err
		}
		ents, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if err := copyAll(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), prog); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, &counting{in, prog})
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != st.Size() {
		err = fmt.Errorf("只复制了 %d / %d 字节", n, st.Size())
	}
	if err != nil {
		return err
	}
	os.Chtimes(dst, st.ModTime(), st.ModTime())
	prog.Files.Add(1)
	return nil
}

type counting struct {
	r    io.Reader
	prog *Progress
}

func (c *counting) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.prog.Bytes.Add(int64(n))
	return n, err
}

func size(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
}

func measure(p string) (files int, bytes int64) {
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				files++
				bytes += info.Size()
			}
		}
		return nil
	})
	return files, bytes
}

// real is a path with its links resolved, as far as it exists (the rest kept as given).
func real(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(real(parent), filepath.Base(p))
}

// within: p is inside dir (not dir itself).
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func existingParent(p string) string {
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		up := filepath.Dir(p)
		if up == p {
			return p
		}
		p = up
	}
}

// writable tries a file in the folder (made if missing, and removed again if this made it).
func writable(dir string) error {
	made := false
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		made = true
	}
	f, err := os.CreateTemp(dir, ".workbench-write-test-*")
	if err == nil {
		f.Close()
		os.Remove(f.Name())
	}
	if made {
		os.Remove(dir)
	}
	return err
}

// UserError is a message for the person (bad choice of folder), not a failure of the program.
type UserError struct{ Msg string }

func (e UserError) Error() string { return e.Msg }

func userErr(format string, a ...any) error { return UserError{fmt.Sprintf(format, a...)} }

func linkErr(err error) error {
	return UserError{fmt.Sprintf("建软链接失败：%v。Windows 上要先在系统设置里打开「开发者模式」才能建软链接，或者改用「全部移动」", err)}
}
