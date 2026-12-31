package model

import (
	"encoding/json"
	"testing"
)

func TestCleanShotAdv(t *testing.T) {
	run := func(in string) string {
		var raw any
		json.Unmarshal([]byte(in), &raw)
		b, _ := json.Marshal(CleanShotAdv(raw))
		return string(b)
	}
	for _, c := range []struct{ in, want string }{
		{`null`, `null`}, {`{}`, `null`}, {`{"steps":"","cfg":null,"spark":""}`, `null`},
		{`{"steps":12,"cfg":4.5,"negative":"x","sampler":"euler","shift":6,"spark":"on","spark_keep":0.3,"ref_cache":"off","effort":"max","seed":7,"slg":true}`,
			`{"seed":7,"steps":12,"cfg":4.5,"negative":"x","slg":true,"sampler":"euler","shift":6,"spark":"on","spark_keep":0.3,"ref_cache":"off","effort":"max"}`},
		{`{"steps":500,"sampler":"rm -rf","shift":-1,"spark":"yes","effort":"x"}`, `null`},
		{`{"dials":[{"name":"a","strength":9},{"name":""}]}`, `{"dials":[{"name":"a","strength":3}]}`},
	} {
		if got := run(c.in); got != c.want {
			t.Errorf("%s\n got  %s\n want %s", c.in, got, c.want)
		}
	}
}
