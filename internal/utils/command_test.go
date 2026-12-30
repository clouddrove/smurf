package utils

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sometool"), []byte("#!/bin/sh\necho hi\n"), 0o700); err != nil { // #nosec G306 -- must be executable
		t.Fatal(err)
	}

	t.Setenv("PATH", dir)
	if cmd := Command(context.Background(), "sometool"); cmd.Err != nil || cmd.Path != filepath.Join(dir, "sometool") {
		t.Errorf("path = %q, err = %v", cmd.Path, cmd.Err)
	}
	if err := Command(context.Background(), "missing").Run(); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("missing tool: err = %v, want ErrNotFound", err)
	}

	// A repository must not be able to supply its own "helm".
	t.Chdir(dir)
	t.Setenv("PATH", ".")
	if err := Command(context.Background(), "sometool").Run(); !errors.Is(err, exec.ErrDot) {
		t.Errorf("tool in the current directory: err = %v, want ErrDot", err)
	}
}
