package daemon

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary doubles as the background process: DAEMON_HELPER=sleep waits for TERM, =ignore ignores
// it (to be killed), =exit exits at once, =http serves on DAEMON_PORT.
func TestMain(m *testing.M) {
	switch os.Getenv("DAEMON_HELPER") {
	case "":
		os.Exit(m.Run())
	case "exit":
		fmt.Println("cannot start")
		os.Exit(1)
	case "ignore":
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(time.Minute)
	case "http":
		http.ListenAndServe("127.0.0.1:"+os.Getenv("DAEMON_PORT"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	default:
		fmt.Println("helper up", os.Args[1:])
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGTERM)
		<-c
		fmt.Println("helper stopping")
	}
}

func proc(t *testing.T, helper string) *Proc {
	t.Setenv("DAEMON_HELPER", helper)
	root := t.TempDir()
	return &Proc{Root: root, Var: root + "/var", Name: "runner", Exe: os.Args[0]}
}

func TestIsOurs(t *testing.T) {
	for argv, want := range map[string]bool{
		"/x/workbench --root /r runner":          true,
		"/x/workbench --root /r web --port 7861": false,
		"/x/workbench --root /r2 runner":         false,
		"/usr/bin/sleep 100":                     false,
		"/x/workbench --root /r":                 false,
	} {
		if got := IsOurs(strings.Fields(argv), "/r", "runner"); got != want {
			t.Errorf("%q: %v", argv, got)
		}
	}
}

func TestStartStop(t *testing.T) {
	p := proc(t, "sleep")
	if p.PID() != 0 || p.Crashed() {
		t.Fatal("nothing started yet")
	}
	pid, already, err := p.Start("--extra")
	if err != nil || already || pid == 0 {
		t.Fatalf("start: %d %v %v", pid, already, err)
	}
	if !p.Alive(300 * time.Millisecond) {
		t.Fatalf("not alive; log: %s", p.LogTail(5))
	}
	if again, already, _ := p.Start(); !already || again != pid {
		t.Errorf("second start: %d %v", again, already)
	}
	if was, killed := p.Stop(5 * time.Second); !was || killed {
		t.Errorf("stop: %v %v", was, killed)
	}
	if p.PID() != 0 || p.Crashed() {
		t.Error("still there after stop, or a stop counted as a crash")
	}
	if log := p.LogTail(5); !strings.Contains(log, "helper up [--root "+p.Root+" runner --extra]") || !strings.Contains(log, "helper stopping") {
		t.Errorf("log: %q", log)
	}
	// the next start keeps this log as .log.1
	p.Start()
	defer p.Stop(time.Second)
	if !strings.Contains(Tail(p.LogFile()+".1", 5), "helper stopping") {
		t.Error("previous log not kept")
	}
}

func TestKillAfterWait(t *testing.T) {
	p := proc(t, "ignore")
	p.Start()
	time.Sleep(200 * time.Millisecond)
	if was, killed := p.Stop(500 * time.Millisecond); !was || !killed {
		t.Errorf("stop: %v %v", was, killed)
	}
	time.Sleep(100 * time.Millisecond)
	if p.PID() != 0 {
		t.Error("not killed")
	}
}

func TestExitsAtOnceAndCrash(t *testing.T) {
	p := proc(t, "exit")
	p.Start()
	if p.Alive(300 * time.Millisecond) {
		t.Fatal("should have exited")
	}
	if !p.Crashed() {
		t.Error("an exit without stop is a crash")
	}
	if !strings.Contains(p.LogTail(3), "cannot start") {
		t.Errorf("log: %q", p.LogTail(3))
	}
}

// a pid file naming some other program is not ours
func TestReusedPid(t *testing.T) {
	p := proc(t, "sleep")
	os.MkdirAll(p.Var, 0o755)
	os.WriteFile(p.PidFile(), []byte(fmt.Sprint(os.Getpid())), 0o644)
	if p.PID() != 0 {
		t.Error("the test process itself counted as the runner")
	}
}

func TestWaitHTTP(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	p := proc(t, "http")
	t.Setenv("DAEMON_PORT", fmt.Sprint(port))
	p.Start()
	defer p.Stop(time.Second)
	if !p.WaitHTTP(fmt.Sprintf("http://127.0.0.1:%d/", port), 5*time.Second) {
		t.Error("did not answer")
	}
	q := proc(t, "exit")
	q.Start()
	t0 := time.Now()
	if q.WaitHTTP("http://127.0.0.1:1/", 10*time.Second) || time.Since(t0) > 3*time.Second {
		t.Error("a dead process should end the wait early")
	}
}
