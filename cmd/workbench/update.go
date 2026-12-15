package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/update"
)

// userAgent is what the workbench calls itself to GitHub (nothing about the user).
func userAgent() string { return "tela-workbench/" + version }

// runUpdate is `workbench update [--check | --rollback]`.
func runUpdate(root string, args []string) int {
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if cfg.UpdateAPI != "" {
		update.API = cfg.UpdateAPI
	}
	mode := ""
	if len(args) > 0 {
		mode = args[0]
	}
	c, err := newCtl(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// restart what runs, so it runs the program now at installExe
	restart := func() int {
		if c.web.PID() == 0 && c.runner.PID() == 0 {
			fmt.Println("the workbench is not running: the next start uses it")
			return 0
		}
		return runCtl(root, "restart", nil)
	}
	switch mode {
	case "--rollback":
		if running, queued, err := c.jobs(); err == nil && running+queued > 0 {
			fmt.Fprintf(os.Stderr, "%d job(s) queued or running: wait for them or cancel them first\n", running+queued)
			return 1
		}
		was := update.OldVersion(installExe)
		if err := update.Rollback(installExe); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("back to %s (the newer one is kept as %s.old)\n", was, installExe)
		return restart()
	case "", "--check":
	default:
		fmt.Fprintln(os.Stderr, "usage: workbench update [--check | --rollback]")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 10 * time.Minute}
	rel, err := update.Latest(ctx, client, userAgent())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("this version:  ", version)
	if rel == nil {
		fmt.Println("latest release: none published yet")
		return 0
	}
	fmt.Println("latest release:", rel.Tag, " ", rel.URL)
	if !update.Newer(rel.Tag, version) {
		if _, ok := update.ParseVersion(version); !ok {
			fmt.Println("this is a build from source: update it with git pull and make build")
		} else {
			fmt.Println("up to date")
		}
		return 0
	}
	if mode == "--check" {
		fmt.Println("a newer version is out: workbench update installs it")
		return 0
	}
	if why := update.Problem(rel, version, installExe); why != "" {
		fmt.Fprintln(os.Stderr, why)
		return 1
	}
	if running, queued, err := c.jobs(); err == nil && running+queued > 0 {
		fmt.Fprintf(os.Stderr, "%d job(s) queued or running: update when they are done\n", running+queued)
		return 1
	}
	last := -1
	err = update.Install(ctx, client, rel, installExe, userAgent(), func(done, total int64) {
		if total > 0 && int(done*10/total) != last {
			last = int(done * 10 / total)
			fmt.Printf("  %d%%\n", last*10)
		}
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("installed %s (the previous one is kept as %s.old; workbench update --rollback goes back)\n", rel.Tag, installExe)
	return restart()
}
