package settings

const keyOutputs = "outputs_dir"

// OutputsDir is the works folder chosen in 「设置 › 作品文件夹」 ("" = outputs/ in the install folder). It is
// read at start-up: changing it goes with a move or link of the works and a restart (web/api_outputs.go).
func (s Store) OutputsDir() string {
	var v string
	s.DB.GetSetting(keyOutputs, &v)
	return v
}

// SetOutputsDir saves it ("" = back to the default).
func (s Store) SetOutputsDir(v string) error { return s.DB.PutSetting(keyOutputs, v) }
