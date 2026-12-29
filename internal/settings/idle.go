package settings

const keyIdleFree = "engine_idle_free"

// IdleFreeChoices are the minutes 「设置 › 渲染引擎」 offers; 0 = never.
var IdleFreeChoices = []int{0, 10, 30, 60}

// DefaultIdleFree is what a new install uses: the engine gives the GPU back after half an hour of quiet.
const DefaultIdleFree = 30

// IdleFree is how many quiet minutes tela serve waits before it frees the GPU (--idle-unload-seconds,
// tela 0.5.26; it reloads by itself on the next job). 0 = never.
func (s Store) IdleFree() int {
	v := DefaultIdleFree
	s.DB.GetSetting(keyIdleFree, &v)
	if v < 0 {
		v = 0
	}
	return v
}

// SetIdleFree saves it; the engine takes it at its next start.
func (s Store) SetIdleFree(minutes int) error { return s.DB.PutSetting(keyIdleFree, minutes) }
