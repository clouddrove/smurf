package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With -o json or sarif the user saw only "exit status 1".
func TestTrivy_ErrorNamesTheCause(t *testing.T) {
	bin := t.TempDir()
	// #nosec G306 -- the fake has to be executable
	if err := os.WriteFile(filepath.Join(bin, "trivy"), []byte("#!/bin/sh\necho 'unable to find the image' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, format := range []string{"table", "json"} {
		err := Trivy("app:v1", ScanOptions{Format: format}, false)
		if err == nil || !strings.Contains(err.Error(), "unable to find the image") {
			t.Errorf("%s: got %v", format, err)
		}
	}
}
