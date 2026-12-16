package settings

// The Hugging Face and Civitai tokens typed into 「设置 › 下载模型」. They are only ever read by the
// downloads (sent to that site alone); the page is told whether one is saved, never the value.

const (
	keyHFToken      = "hf_token"
	keyCivitaiToken = "civitai_token"
)

func (s Store) token(key string) string {
	var v string
	s.DB.GetSetting(key, &v)
	return v
}

// HFToken is the saved Hugging Face token ("" = none).
func (s Store) HFToken() string { return s.token(keyHFToken) }

// CivitaiToken is the saved Civitai API key ("" = none).
func (s Store) CivitaiToken() string { return s.token(keyCivitaiToken) }

// SetHFToken saves it ("" removes it).
func (s Store) SetHFToken(v string) error { return s.DB.PutSetting(keyHFToken, v) }

// SetCivitaiToken saves it ("" removes it).
func (s Store) SetCivitaiToken(v string) error { return s.DB.PutSetting(keyCivitaiToken, v) }
