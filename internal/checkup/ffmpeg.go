package checkup

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/ulikunitz/xz"
)

// FFmpegRelease is where static ffmpeg builds come from (BtbN/FFmpeg-Builds: static, GPL build, so x264 is
// in; a checksums.sha256 next to them). A variable so tests can use a local server.
var FFmpegRelease = "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest"

func ffmpegArch() string {
	switch {
	case runtime.GOOS == "windows" && runtime.GOARCH == "arm64":
		return "winarm64"
	case runtime.GOOS == "windows":
		return "win64"
	case runtime.GOARCH == "arm64":
		return "linuxarm64"
	}
	return "linux64"
}

// ffmpegExt is the archive type of the builds for this system.
func ffmpegExt() string {
	if runtime.GOOS == "windows" {
		return ".zip"
	}
	return ".tar.xz"
}

// pickFFmpeg chooses from checksums.sha256 the newest release build (ffmpeg-nX.Y-latest-<arch>-gpl-X.Y.tar.xz),
// else the master build. It returns the file name and its sha256.
func pickFFmpeg(sums string) (name, sum string, err error) {
	re := regexp.MustCompile(`^ffmpeg-n(\d+)\.(\d+)-latest-` + ffmpegArch() + `-gpl-[\d.]+` + regexp.QuoteMeta(ffmpegExt()) + `$`)
	bestMaj, bestMin := -1, -1
	master := [2]string{}
	sc := bufio.NewScanner(strings.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 {
			continue
		}
		file := strings.TrimPrefix(f[1], "*")
		if m := re.FindStringSubmatch(file); m != nil {
			maj, _ := strconv.Atoi(m[1])
			mnr, _ := strconv.Atoi(m[2])
			if maj > bestMaj || (maj == bestMaj && mnr > bestMin) {
				bestMaj, bestMin, name, sum = maj, mnr, file, f[0]
			}
		} else if file == "ffmpeg-master-latest-"+ffmpegArch()+"-gpl"+ffmpegExt() {
			master = [2]string{file, f[0]}
		}
	}
	switch {
	case name != "":
		return name, sum, nil
	case master[0] != "":
		return master[0], master[1], nil
	}
	return "", "", fmt.Errorf("checksums.sha256 lists no %s build", ffmpegArch())
}

func httpGet(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tela-workbench")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return resp, nil
}

// progressWriter reports bytes written so far.
type progressWriter struct {
	done int64
	fn   func(int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if p.fn != nil {
		p.fn(p.done)
	}
	return len(b), nil
}

// DownloadFFmpeg puts a static ffmpeg and ffprobe (and the build's license) into dest. progress gets bytes
// done and the total (0 when unknown). It returns the archive's name.
func DownloadFFmpeg(ctx context.Context, client *http.Client, dest string, progress func(done, total int64)) (string, error) {
	resp, err := httpGet(ctx, client, FFmpegRelease+"/checksums.sha256")
	if err != nil {
		return "", err
	}
	sums, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return "", err
	}
	name, want, err := pickFFmpeg(string(sums))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	archive := filepath.Join(dest, name+".part")
	defer os.Remove(archive)
	resp, err = httpGet(ctx, client, FFmpegRelease+"/"+name)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	f, err := os.Create(archive)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	pw := &progressWriter{fn: func(n int64) {
		if progress != nil {
			progress(n, resp.ContentLength)
		}
	}}
	_, err = io.Copy(io.MultiWriter(f, h, pw), io.LimitReader(resp.Body, 1<<30))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return "", fmt.Errorf("%s: sha256 does not match checksums.sha256", name)
	}
	if err := extractFFmpeg(archive, dest); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return name, nil
}

// extractFFmpeg takes bin/ffmpeg, bin/ffprobe and LICENSE.txt out of the .tar.xz, each through a temporary
// name so a half-written binary never sits in dest.
// archiveFiles calls fn for every regular file of a .tar.xz or .zip archive (told apart by their first bytes).
func archiveFiles(archive string, fn func(name string, r io.Reader) error) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	magic := make([]byte, 2)
	if _, err := io.ReadFull(f, magic); err != nil {
		return err
	}
	if string(magic) == "PK" {
		st, err := f.Stat()
		if err != nil {
			return err
		}
		zr, err := zip.NewReader(f, st.Size())
		if err != nil {
			return err
		}
		for _, zf := range zr.File {
			if zf.FileInfo().IsDir() {
				continue
			}
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			err = fn(zf.Name, rc)
			rc.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// BtbN packs with `xz -9`-like settings: a 256 MB dictionary, above the library's default cap of 128 MB
	xr, err := xz.ReaderConfig{DictCap: 512 << 20}.NewReader(bufio.NewReader(f))
	if err != nil {
		return err
	}
	tr := tar.NewReader(xr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg {
			if err := fn(hdr.Name, tr); err != nil {
				return err
			}
		}
	}
}

func extractFFmpeg(archive, dest string) error {
	ffmpeg, ffprobe := "bin/"+osutil.Exe("ffmpeg"), "bin/"+osutil.Exe("ffprobe")
	want := map[string]os.FileMode{ffmpeg: 0o755, ffprobe: 0o755, "LICENSE.txt": 0o644}
	got := map[string]bool{}
	err := archiveFiles(archive, func(name string, r io.Reader) error {
		parts := strings.SplitN(name, "/", 2) // <top folder>/bin/ffmpeg
		if len(parts) != 2 {
			return nil
		}
		mode, ok := want[parts[1]]
		if !ok {
			return nil
		}
		out := filepath.Join(dest, path.Base(parts[1]))
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, io.LimitReader(r, 512<<20)); err != nil {
			return err
		}
		if err := os.WriteFile(out+".new", buf.Bytes(), mode); err != nil {
			return err
		}
		if err := os.Rename(out+".new", out); err != nil {
			return err
		}
		got[parts[1]] = true
		return nil
	})
	if err != nil {
		return err
	}
	if !got[ffmpeg] || !got[ffprobe] {
		return fmt.Errorf("the archive has no %s and %s", ffmpeg, ffprobe)
	}
	return nil
}
