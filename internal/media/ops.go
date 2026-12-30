package media

import (
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
)

const (
	short  = 60 * time.Second
	medium = 120 * time.Second
	long   = 600 * time.Second
)

var x264 = []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "16", "-pix_fmt", "yuv420p"}

// checkFrames compares what a step wrote with the frames it was asked for. strict = the count matters to
// what comes next (tela refuses a canvas or dub clip of the wrong length); otherwise a mismatch is logged.
func (t *Tools) checkFrames(step, path string, want int, strict bool) error {
	got, err := t.FrameCount(path)
	if err != nil {
		return err
	}
	if got == want {
		return nil
	}
	if strict {
		return apperr.User("%s：写出 %d 帧，应该是 %d 帧（ffmpeg 版本或原视频的问题）", step, got, want)
	}
	slog.Warn("frame count differs", "step", step, "path", path, "got", got, "want", want)
	return nil
}

// Poster writes a JPEG still from a video, at most 720 px wide.
func (t *Tools) Poster(video, out string, at float64) error {
	return t.FFmpeg(short, "-ss", f2(at), "-i", video, "-frames:v", "1",
		"-vf", "scale='min(720,iw)':-2", "-q:v", "4", out)
}

// FrameAt writes the frame at a time.
func (t *Tools) FrameAt(video string, at float64, out string) error {
	return t.FFmpeg(short, "-ss", f3(math.Max(0, at)), "-i", video, "-frames:v", "1", out)
}

// Grow writes a picture scaled up by px pixels each way.
func (t *Tools) Grow(img string, px int, out string) error {
	return t.FFmpeg(short, "-i", img, "-vf", fmt.Sprintf("scale=iw+%d:ih+%d:flags=lanczos", px, px), "-frames:v", "1", out)
}

// LastFrame writes the final frame.
func (t *Tools) LastFrame(video, out string) error {
	return t.FFmpeg(short, "-sseof", "-0.2", "-i", video, "-update", "1", "-frames:v", "1", out)
}

// ContactSheet writes a strip of evenly spaced frames (of the part from start), used to show a video to the
// prompt AI. seconds 0 = to the end.
func (t *Tools) ContactSheet(video, out string, cols int, start, seconds float64) error {
	info, err := t.Probe(video)
	if err != nil {
		return err
	}
	span := info.Duration
	if seconds > 0 {
		span = seconds
	}
	dur := math.Max(0.1, math.Min(span, info.Duration-start))
	fps := info.FPS
	if fps == 0 {
		fps = FPS
	}
	n := max(1, int(dur*fps))
	step := max(1, n/cols)
	return t.FFmpeg(medium, "-ss", f3(start), "-t", f3(dur), "-i", video, "-vf",
		fmt.Sprintf("select='not(mod(n\\,%d))',scale=240:-2,tile=%dx1", step, cols),
		"-frames:v", "1", out)
}

// Trim cuts frames frames at 24 fps from start, keeping the soundtrack in sync. strict: the result must have
// exactly that many frames.
func (t *Tools) Trim(video string, start float64, frames int, out string, strict bool) error {
	dur := float64(frames) / FPS
	args := []string{"-ss", f3(start), "-i", video, "-t", f4(dur), "-vf", fmt.Sprintf("fps=%d", FPS),
		"-frames:v", strconv.Itoa(frames)}
	args = append(append(args, x264...), "-c:a", "aac", "-b:a", "192k", out)
	if err := t.FFmpeg(long, args...); err != nil {
		return err
	}
	return t.checkFrames("剪辑视频", out, frames, strict)
}

// Cut writes the part of a video between two times, re-encoded at 24 fps with its sound.
func (t *Tools) Cut(video string, start, end float64, out string) error {
	args := []string{"-ss", f3(start), "-i", video, "-t", f4(math.Max(0.04, end-start)), "-vf", fmt.Sprintf("fps=%d", FPS)}
	args = append(append(args, x264...), "-c:a", "aac", "-b:a", "192k", out)
	return t.FFmpeg(long, args...)
}

// TailClip writes the last frames frames (24 fps) of a video, for tela --extend, and returns where they start.
// It starts a hair early so a duration that rounds down still yields every frame.
func (t *Tools) TailClip(video string, frames int, out string) (float64, error) {
	info, err := t.Probe(video)
	if err != nil {
		return 0, err
	}
	start := math.Max(0, info.Duration-float64(frames)/FPS-0.05)
	return start, t.Trim(video, start, frames, out, true)
}

// PadClip writes frames frames at 24 fps from start, silent; past the end of the part the last frame is held.
// tela --dub writes sound for whole 17k+5 blocks and a canvas must be as long as the render, so the clip is
// padded up to one — and must come out at exactly that length.
func (t *Tools) PadClip(video string, start, seconds float64, frames int, out string) error {
	args := []string{"-ss", f3(start), "-t", f4(seconds), "-i", video,
		"-vf", fmt.Sprintf("fps=%d,tpad=stop_mode=clone:stop=%d", FPS, frames), "-frames:v", strconv.Itoa(frames)}
	args = append(append(args, x264...), "-an", out)
	if err := t.FFmpeg(long, args...); err != nil {
		return err
	}
	return t.checkFrames("补齐视频长度", out, frames, true)
}

// Edges writes a Canny-style edge video (white lines on black) for ControlNet.
func (t *Tools) Edges(video, out string) error {
	return t.FFmpeg(long, "-i", video, "-vf", "edgedetect=low=0.08:high=0.25,format=yuv420p", "-an",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "16", out)
}

// CopyAudio puts audioSrc's sound under a video. The picture decides the length: every frame is copied as it
// is and the sound is padded with silence or cut to the video's duration. (Not -shortest: H3's sound often
// ends a hair before the picture, and some ffmpeg builds then end the video a few frames early.)
func (t *Tools) CopyAudio(videoNoAudio, audioSrc, out string) error {
	src, err := t.Probe(audioSrc)
	if err != nil {
		return err
	}
	if !src.HasAudio {
		return t.FFmpeg(long, "-i", videoNoAudio, "-map", "0:v:0", "-c:v", "copy", out)
	}
	frames, err := t.FrameCount(videoNoAudio)
	if err != nil {
		return err
	}
	dur := float64(frames) / FPS
	if frames == 0 {
		info, err := t.Probe(videoNoAudio)
		if err != nil {
			return err
		}
		dur = info.Duration
	}
	if err := t.FFmpeg(long, "-i", videoNoAudio, "-i", audioSrc, "-map", "0:v:0", "-map", "1:a:0",
		"-c:v", "copy", "-af", fmt.Sprintf("apad=whole_dur=%s,atrim=end=%s", f6(dur), f6(dur)),
		"-c:a", "aac", "-b:a", "192k", out); err != nil {
		return err
	}
	if frames > 0 {
		return t.checkFrames("放回声音", out, frames, true)
	}
	return nil
}

// Assemble concatenates clips (each scaled / padded to W×H at 24 fps) and lays an optional music bed.
func (t *Tools) Assemble(clips []string, out string, width, height int, music string, musicVolume, fade float64) error {
	if len(clips) == 0 {
		return apperr.User("没有可以合成的镜头")
	}
	var args, filters []string
	total := 0.0
	for i, c := range clips {
		info, err := t.Probe(c)
		if err != nil {
			return err
		}
		total += info.Duration
		args = append(args, "-i", c)
		filters = append(filters, fmt.Sprintf(
			"[%d:v]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=%d,format=yuv420p[v%d]",
			i, width, height, width, height, FPS, i))
		if info.HasAudio {
			filters = append(filters, fmt.Sprintf("[%d:a]aresample=48000,aformat=channel_layouts=stereo,apad,atrim=0:%s[a%d]",
				i, f4(info.Duration), i))
		} else {
			filters = append(filters, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=0:%s[a%d]", f4(info.Duration), i))
		}
	}
	n := len(clips)
	var cat strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&cat, "[v%d][a%d]", i, i)
	}
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[vc][ac]", cat.String(), n))
	amap := "[ac]"
	if music != "" {
		args = append(args, "-i", music)
		filters = append(filters,
			fmt.Sprintf("[%d:a]aresample=48000,aformat=channel_layouts=stereo,volume=%s,atrim=0:%s,afade=t=out:st=%s:d=1.5[m]",
				n, f2(musicVolume), f3(total), f3(math.Max(0, total-1.5))),
			"[ac][m]amix=inputs=2:duration=first:normalize=0[af]")
		amap = "[af]"
	}
	vmap := "[vc]"
	if fade > 0 {
		filters = append(filters, fmt.Sprintf("[vc]fade=t=in:st=0:d=%s,fade=t=out:st=%s:d=%s[vf]", G(fade), f3(math.Max(0, total-fade)), G(fade)))
		vmap = "[vf]"
	}
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", vmap, "-map", amap,
		"-c:v", "libx264", "-preset", "medium", "-crf", "17", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", out)
	return t.FFmpeg(30*time.Minute, args...)
}
