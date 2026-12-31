package terraform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindBinary(t *testing.T) {
	t.Setenv("SMURF_STF_TOOL", "")
	both, onlyTofu := t.TempDir(), t.TempDir()
	for _, f := range []string{filepath.Join(both, "terraform"), filepath.Join(both, "tofu"), filepath.Join(onlyTofu, "tofu")} {
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o700); err != nil { // #nosec G306 -- a program
			t.Fatal(err)
		}
	}
	defer func() { Tool = "" }()
	for _, tc := range []struct{ tool, path, want string }{
		{"", both, "terraform"}, {"tofu", both, "tofu"}, {"", onlyTofu, "tofu"},
		{"terraform", onlyTofu, ""}, {"", t.TempDir(), ""}, {"rm", both, ""},
	} {
		t.Setenv("PATH", tc.path)
		Tool = tc.tool
		got, err := findBinary()
		if (err != nil) != (tc.want == "") || (err == nil && filepath.Base(got) != tc.want) {
			t.Errorf("%+v: got %q, %v", tc, got, err)
		}
	}
	t.Setenv("PATH", both)
	t.Setenv("SMURF_STF_TOOL", "tofu")
	Tool = "terraform"
	if got, err := findBinary(); err != nil || filepath.Base(got) != "tofu" {
		t.Errorf("SMURF_STF_TOOL must win: got %q, %v", got, err)
	}
}
