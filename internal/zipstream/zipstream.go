// Package zipstream writes a zip of existing files straight to a response, never to disk (home quota):
// entries are stored, not compressed (video and pictures already are), and bytes go out as they are read.
package zipstream

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// Entry is a file on disk (Path) or bytes in memory (Data), stored under Name.
type Entry struct {
	Path string
	Data []byte
	Name string
}

// Stream writes the zip.
func Stream(w io.Writer, entries []Entry) error {
	zw := zip.NewWriter(w)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.Name, Method: zip.Store, Modified: time.Now()}
		if err := add(zw, hdr, e); err != nil {
			return err
		}
		if f, ok := w.(interface{ Flush() }); ok {
			f.Flush()
		}
	}
	return zw.Close()
}

func add(zw *zip.Writer, hdr *zip.FileHeader, e Entry) error {
	var src io.Reader = bytes.NewReader(e.Data)
	if e.Data == nil && e.Path != "" {
		f, err := os.Open(e.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		if st, err := f.Stat(); err == nil {
			hdr.Modified = st.ModTime()
		}
		src = f
	}
	dst, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(dst, src, make([]byte, 1<<20))
	return err
}

var unsafe = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

// SafeName makes a file name safe on every system (at most 80 characters); fallback when nothing is left.
func SafeName(name, fallback string) string {
	name = strings.Trim(unsafe.ReplaceAllString(name, "_"), " .")
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	if name == "" {
		return fallback
	}
	return name
}

// Unique gives clashing names a (2), (3)… so no file overwrites another on unzip.
func Unique(names []string) []string {
	seen := map[string]int{}
	out := make([]string, len(names))
	for i, n := range names {
		key := strings.ToLower(n)
		if seen[key] > 0 {
			seen[key]++
			if dot := strings.LastIndexByte(n, '.'); dot >= 0 {
				n = fmt.Sprintf("%s (%d).%s", n[:dot], seen[key], n[dot+1:])
			} else {
				n = fmt.Sprintf("%s (%d)", n, seen[key])
			}
		} else {
			seen[key] = 1
		}
		out[i] = n
	}
	return out
}

// Disposition is the Content-Disposition header that offers a download under a (non-ASCII) name.
func Disposition(filename string) string {
	return `attachment; filename="download.zip"; filename*=UTF-8''` + quote(filename)
}

// quote is Python's urllib.parse.quote: everything but letters, digits, "_.-~/" is percent-encoded.
func quote(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
