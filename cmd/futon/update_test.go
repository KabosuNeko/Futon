//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestUpdateLeavesPackagedCopiesAlone runs real builds of futon with a PATH
// that holds nothing but fakes: bash, which would run install.sh, only logs.
func TestUpdateLeavesPackagedCopiesAlone(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	build := func(name, flags string) string {
		path := filepath.Join(dir, name)
		if out, err := exec.Command("go", "build", "-ldflags", flags, "-o", path, ".").CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, out)
		}
		return path
	}
	dev, versioned := build("dev", ""), build("versioned", "-X main.Version=0.0.1")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dev, link); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name, binary string
		tool, args   string // the package manager and how it is asked for an owner
		owned        bool
		want         string
	}{
		{"pacman, dev build", dev, "pacman", "-Qo", true, "pacman -Syu"},
		{"pacman, through a symlink", link, "pacman", "-Qo", true, "pacman -Syu"},
		{"pacman, versioned build", versioned, "pacman", "-Qo", true, "pacman -Syu"},
		{"dpkg", dev, "dpkg", "-S", true, "apt upgrade"},
		{"rpm", dev, "rpm", "-qf", true, "dnf upgrade"},
		{"own build next to pacman", dev, "pacman", "-Qo", false, "Running install.sh"},
		{"no package manager", dev, "", "", false, "Running install.sh"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := t.TempDir()
			log := filepath.Join(bin, "log")
			fake := func(name, body string) {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			fake("bash", `echo installed >> "`+log+`"`)
			if c.tool != "" {
				owned := "/elsewhere"
				if c.owned {
					owned, _ = filepath.EvalSymlinks(c.binary)
				}
				fake(c.tool, `[ "$1" = "`+c.args+`" ] && [ "$2" = "`+owned+`" ]`)
			}
			cmd := exec.Command(c.binary, "update")
			// The proxy keeps a versioned build from asking GitHub.
			cmd.Env = []string{"PATH=" + bin, "HOME=" + bin, "HTTPS_PROXY=http://127.0.0.1:1"}
			out, err := cmd.CombinedOutput()
			_, statErr := os.Stat(log)
			if installed := statErr == nil; installed == c.owned || (err != nil) != c.owned || !strings.Contains(string(out), c.want) {
				t.Errorf("install.sh ran = %v, err = %v, output:\n%s\nwant %q", installed, err, out, c.want)
			}
		})
	}
}
