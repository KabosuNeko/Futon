package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// versLE reports a <= b for dot-separated versions; a part that is not a
// number counts as 0. The suffix of git describe ("1.4.1-3-gabc1234") is left
// out.
func versLE(a, b string) bool {
	a, _, _ = strings.Cut(a, "-")
	b, _, _ = strings.Cut(b, "-")
	ap := strings.Split(a, ".")
	bp := strings.Split(b, ".")
	for i := 0; i < len(ap) || i < len(bp); i++ {
		var ai, bi int
		if i < len(ap) {
			ai, _ = strconv.Atoi(ap[i])
		}
		if i < len(bp) {
			bi, _ = strconv.Atoi(bp[i])
		}
		if ai > bi {
			return false
		}
		if ai < bi {
			return true
		}
	}
	return true
}

const (
	repoOwner = "KabosuNeko"
	repoName  = "Futon"
)

// installScript downloads install.sh to a private temp file and runs it. The
// URL arrives as $1 so it is never spliced into shell source. curl -f makes an
// HTTP error fail the command instead of executing the error page as bash.
const installScript = `set -eu
tmp=$(mktemp "${TMPDIR:-/tmp}/futon-install.XXXXXX")
trap 'rm -f "$tmp"' EXIT
curl -fsSL "$1" -o "$tmp"
bash "$tmp"`

// installScriptURL returns install.sh at ref: the release tag being installed,
// or main when no tag is known (dev builds).
func installScriptURL(ref string) string {
	if ref == "" {
		ref = "main"
	}
	return "https://raw.githubusercontent.com/" + repoOwner + "/" + repoName + "/" + ref + "/install.sh"
}

// InstallScriptCommand returns the install.sh invocation that `futon update`
// runs. ref is the release tag to take install.sh
// from ("" for main). Callers wire stdin/stdout/stderr.
func InstallScriptCommand(ref string) *exec.Cmd {
	return exec.Command("bash", "-c", installScript, "futon-install", installScriptURL(ref))
}

// packageManagers says how each package manager names the owner of a file, by
// its exit status, and how it updates.
var packageManagers = []struct{ name, ownerFlag, update string }{
	{"pacman", "-Qo", "pacman -Syu"},
	{"dpkg", "-S", "apt upgrade"},
	{"rpm", "-qf", "dnf upgrade"},
}

// PackageUpdateCommand returns the command that updates the running futon when
// a package manager installed it, or "". install.sh would put a second copy in
// /usr/local/bin, in front of the packaged one. It runs the package manager:
// do not call it while drawing.
func PackageUpdateCommand() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, m := range packageManagers {
		if exec.CommandContext(ctx, m.name, m.ownerFlag, path).Run() == nil {
			return m.update
		}
	}
	return ""
}

var apiURL = "https://api.github.com/repos/" + repoOwner + "/" + repoName + "/releases/latest"

type releaseInfo struct {
	TagName string `json:"tag_name"`
}

// CheckForUpdate reports whether the latest GitHub release is newer than
// currentVersion, returning the release tag when one is available.
func CheckForUpdate(currentVersion string) (bool, string, error) {
	if currentVersion == "dev" {
		return false, "", nil
	}

	client := &http.Client{Timeout: 5 * time.Second}

	resp, err := client.Get(apiURL)
	if err != nil {
		return false, "", fmt.Errorf("failed to check update: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, "", fmt.Errorf("check update failed, HTTP status: %d", resp.StatusCode)
	}

	var rel releaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return false, "", fmt.Errorf("failed to parse release info: %w", err)
	}

	latest := strings.TrimPrefix(rel.TagName, "v")
	current := strings.TrimPrefix(currentVersion, "v")

	if versLE(latest, current) {
		return false, "", nil
	}

	return true, rel.TagName, nil
}
