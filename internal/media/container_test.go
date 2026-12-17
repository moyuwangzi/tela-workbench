package media

import (
	"strings"
	"testing"
)

// ffmpeg from the tela image: the folders it reads and writes outside the home folder are mounted.
func TestContainerCommandBinds(t *testing.T) {
	tools := Tools{SIF: "/x.sif", ContainerOK: func() bool { return true }}
	if got, _ := tools.cmd("ffprobe"); strings.Join(got, " ") != "apptainer exec /x.sif ffprobe" {
		t.Errorf("no binds: %q", got)
	}
	tools.Binds = func() []string { return []string{"/data/works", "/data/var"} }
	if got, _ := tools.cmd("ffprobe"); strings.Join(got, " ") != "apptainer exec -B /data/works -B /data/var /x.sif ffprobe" {
		t.Errorf("with binds: %q", got)
	}
}
