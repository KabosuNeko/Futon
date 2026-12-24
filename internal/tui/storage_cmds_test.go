package tui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeletingHistoryReportsAFailedWrite(t *testing.T) {
	home := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(home, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home) // the config folder cannot be created under a file
	t.Setenv("XDG_CONFIG_HOME", "")
	msg, ok := deleteHistoryCmd("x", "P")().(storageSavedMsg)
	if !ok || msg.err == nil {
		t.Errorf("delete result = %#v, want a storageSavedMsg with the error", msg)
	}
}
