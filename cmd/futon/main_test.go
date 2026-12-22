package main

import (
	"os"
	"path/filepath"
	"testing"
)

// go install names the binary after this folder.
func TestGoInstallNamesTheBinaryFuton(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if name := filepath.Base(dir); name != "futon" {
		t.Errorf("go install would build %q, want futon", name)
	}
}
