package changes

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...) // #nosec G204 -- fixed test input
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(path), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSince(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	for _, f := range []string{"a/x", "b/x", "ab/x", "gone/x", "moved/x", "spé cial/x"} {
		write(t, filepath.Join(dir, f))
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "one")
	git(t, dir, "checkout", "-qb", "topic")
	write(t, filepath.Join(dir, "a/committed"))
	git(t, dir, "add", ".")
	git(t, dir, "rm", "-q", "gone/x")
	git(t, dir, "mv", "moved/x", "a/moved")
	git(t, dir, "commit", "-qm", "two")
	// main moves on. That is no change of the topic branch.
	git(t, dir, "checkout", "-q", "main")
	write(t, filepath.Join(dir, "b/y"))
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "three")
	git(t, dir, "checkout", "-q", "topic")
	write(t, filepath.Join(dir, "new/untracked"))
	if err := os.WriteFile(filepath.Join(dir, "spé cial/x"), []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}

	// From a subdirectory, which must not limit the answer.
	set, err := Since(context.Background(), filepath.Join(dir, "a"), "main")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"a": true, "a/committed": true, "a/x": false, "b": false, "ab": false,
		"gone/x": true, "moved": true, "new": true, "spé cial": true, ".": true, "../elsewhere": false,
	} {
		if got := set.Touches(filepath.Join(dir, path)); got != want {
			t.Errorf("Touches(%s) = %v, want %v", path, got, want)
		}
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := set.Deleted(), []string{filepath.Join(root, "gone/x"), filepath.Join(root, "moved/x")}; !slices.Equal(got, want) {
		t.Errorf("Deleted() = %q, want %q", got, want)
	}
	if set.Contains(filepath.Dir(dir)) || !set.Contains(filepath.Join(dir, "b")) {
		t.Error("Contains is wrong about what is in the repository")
	}

	for ref, want := range map[string]string{"": "is empty", "--output=x": "not a branch", "nope": "fetch-depth"} {
		if _, err := Since(context.Background(), dir, ref); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Since(%q) = %v, want %q", ref, err, want)
		}
	}
	if _, err := Since(context.Background(), t.TempDir(), "main"); err == nil || !strings.Contains(err.Error(), "Git repository") {
		t.Errorf("outside a repository: %v", err)
	}
}
