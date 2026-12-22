//go:build !windows

package updater

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runInstallScript runs install.sh with fake curl and sudo: the release comes
// from files in dir, and sudo only logs what it was asked to do.
func runInstallScript(t *testing.T, dir string) (output, sudoLog string, err error) {
	t.Helper()
	script, absErr := filepath.Abs("../../install.sh")
	if absErr != nil {
		t.Fatal(absErr)
	}
	bin := t.TempDir()
	for name, body := range map[string]string{
		"uname": `[ "$1" = -s ] && echo Linux || echo x86_64`,
		"sudo":  `echo "$@" >> "$FAKE/sudo.log"`,
		// A missing file is a 404: an error with -f, an HTML page without it.
		"curl": `fail=; out=; while [ $# -gt 0 ]; do case "$1" in
			-o) out=$2; shift;; -*f*) fail=1;; -*) ;; *) url=$1;; esac; shift; done
			case "$url" in *api.github.com*) echo '"tag_name": "v9.9.9"'; exit;; esac
			src="$FAKE/${url##*/}"
			if [ -f "$src" ]; then cp "$src" "$out"; elif [ -n "$fail" ]; then exit 22; else echo '<html>' > "$out"; fi`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c := exec.Command("bash", script)
	c.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "FAKE="+dir)
	out, err := c.CombinedOutput()
	log, _ := os.ReadFile(filepath.Join(dir, "sudo.log"))
	return string(out), string(log), err
}

func TestInstallScriptInstallsTheBinaryAsRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "futon"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	const name = "futon_9.9.9_linux_amd64.tar.gz"
	if out, err := exec.Command("tar", "-czf", filepath.Join(dir, name), "-C", dir, "futon").CombinedOutput(); err != nil {
		t.Skipf("tar: %v %s", err, out)
	}
	archive, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), name)
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(sums), 0o644); err != nil {
		t.Fatal(err)
	}

	out, log, err := runInstallScript(t, dir)
	if err != nil {
		t.Fatalf("install.sh: %v\n%s", err, out)
	}
	if !strings.Contains(log, "install -m 755 futon /usr/local/bin/futon\n") || strings.Contains(log, "mv ") {
		t.Errorf("sudo ran:\n%s\nwant install, which sets root as the owner, not mv", log)
	}
}

func TestInstallScriptStopsWhenTheDownloadFails(t *testing.T) {
	out, log, err := runInstallScript(t, t.TempDir())
	if err == nil || log != "" {
		t.Fatalf("err = %v, sudo ran %q; want a failure before sudo", err, log)
	}
	if strings.Contains(out, "checksums.txt") {
		t.Errorf("the failed download was treated as an archive:\n%s", out)
	}
}
