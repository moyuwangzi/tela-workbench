package settings

import (
	"sync"
	"sync/atomic"
	"time"
)

// comfySaved counts the saves in this process, so its cached readers see a change at once.
var comfySaved atomic.Int64

const keyComfy = "comfy_models"

// ComfyDir is the ComfyUI models folder chosen in the page: "" = follow COMFYUI_MODELS (or the folder tela
// finds by itself), "off" = none, else the folder.
func (s Store) ComfyDir() string {
	var v string
	s.DB.GetSetting(keyComfy, &v)
	return v
}

// SetComfyDir saves that choice.
func (s Store) SetComfyDir(v string) error {
	err := s.DB.PutSetting(keyComfy, v)
	comfySaved.Add(1)
	return err
}

// ComfyDirFunc is ComfyDir read at most every couple of seconds: the model scans ask it often, and the
// other process (web / runner) sees a change soon after it is saved.
func (s Store) ComfyDirFunc() func() string {
	var mu sync.Mutex
	var val string
	var at time.Time
	var seen int64
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		if n := comfySaved.Load(); n != seen || time.Since(at) > 2*time.Second {
			val, at, seen = s.ComfyDir(), time.Now(), n
		}
		return val
	}
}

const keyDownloadTo = "download_to"

// DownloadToComfy says new downloads go to the ComfyUI models folder (the main folder otherwise).
func (s Store) DownloadToComfy() bool {
	var v string
	s.DB.GetSetting(keyDownloadTo, &v)
	return v == "comfy"
}

// SetDownloadToComfy saves where new downloads go.
func (s Store) SetDownloadToComfy(on bool) error {
	v := "main"
	if on {
		v = "comfy"
	}
	return s.DB.PutSetting(keyDownloadTo, v)
}
