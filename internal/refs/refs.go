// Package refs addresses material files: "u:<name>" an upload, "o:<name>" a finished result,
// "d:<name>" a derived file (a trimmed guide, a grabbed frame).
package refs

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
)

// Roots are the folders behind the prefixes.
type Roots struct {
	Uploads, Outputs, Derived string
}

func (r Roots) dir(prefix string) string {
	switch prefix {
	case "u":
		return r.Uploads
	case "o":
		return r.Outputs
	case "d":
		return r.Derived
	}
	return ""
}

// Resolve turns a ref into the path of an existing file.
func (r Roots) Resolve(ref string) (string, error) {
	prefix, name, _ := strings.Cut(ref, ":")
	dir := r.dir(prefix)
	if dir == "" || name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return "", apperr.User("素材地址无效：%s", ref)
	}
	p := filepath.Join(dir, name)
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		return "", apperr.User("素材不存在或已被删除：%s", name)
	}
	return p, nil
}

// URL is where the browser loads a ref from (relative, so it works behind a path proxy).
func URL(ref string) string {
	prefix, name, _ := strings.Cut(ref, ":")
	switch prefix {
	case "u":
		return "files/uploads/" + name
	case "o":
		return "files/outputs/" + name
	case "d":
		return "files/derived/" + name
	}
	return ""
}

// Valid reports whether a string looks like a ref (has a known prefix).
func Valid(ref string) bool {
	prefix, name, ok := strings.Cut(ref, ":")
	return ok && name != "" && (prefix == "u" || prefix == "o" || prefix == "d")
}
