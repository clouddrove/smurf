// Package changes tells which files differ from a Git commit, so that a command
// can skip what did not change.
package changes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Set holds the files that changed, as absolute paths.
type Set struct {
	root  string
	files []string
}

// Since returns the files that differ between ref and the working tree of the
// repository that dir is in, including files that are not committed yet. When
// both sides moved on, it compares with their last common commit, as a pull
// request does.
func Since(ctx context.Context, dir, ref string) (*Set, error) {
	if ref == "" {
		return nil, errors.New("--changed-since is empty: name a branch, tag or commit")
	}
	if strings.HasPrefix(ref, "-") {
		return nil, fmt.Errorf("--changed-since %q is not a branch, tag or commit", ref)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, fmt.Errorf("--changed-since needs git: %w", err)
	}
	run := func(args ...string) (string, error) {
		c := exec.CommandContext(ctx, git, append([]string{"-C", dir}, args...)...) // #nosec G204 -- fixed arguments, and a ref that is no option
		var stderr bytes.Buffer
		c.Stderr = &stderr
		out, err := c.Output()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
		}
		return string(out), nil
	}

	root, err := run("rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("--changed-since needs a Git repository: %w", err)
	}
	root = resolve(strings.TrimRight(root, "\r\n"))

	base, err := run("merge-base", ref, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("cannot compare with %q. In CI, fetch the whole history first (fetch-depth: 0 in actions/checkout): %w", ref, err)
	}
	// Without rename detection a moved file counts for the old place too.
	diff, err := run("diff", "--name-only", "--no-renames", "--no-relative", "--no-ext-diff", "-z", strings.TrimSpace(base), "--")
	if err != nil {
		return nil, fmt.Errorf("cannot compare with %q: %w", ref, err)
	}
	untracked, err := run("-C", root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("cannot list new files: %w", err)
	}

	set := &Set{root: root}
	for _, name := range strings.Split(diff+untracked, "\x00") {
		if name != "" {
			set.files = append(set.files, filepath.Join(root, filepath.FromSlash(name)))
		}
	}
	return set, nil
}

// Touches reports whether a changed file is one of paths or below one of them.
// Git knows nothing about paths outside the repository, so those never match.
func (s *Set) Touches(paths ...string) bool {
	for _, p := range paths {
		p = resolve(p)
		for _, file := range s.files {
			// A submodule is one entry, so it can also be above the path.
			if within(p, file) || within(file, p) {
				return true
			}
		}
	}
	return false
}

// Deleted returns the files that ref has and the working tree has not.
func (s *Set) Deleted() []string {
	var gone []string
	for _, file := range s.files {
		if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
			gone = append(gone, file)
		}
	}
	return gone
}

// Unchanged reports whether none of paths differs from ref, for commands that
// then have nothing to do.
func Unchanged(ctx context.Context, ref string, paths ...string) (bool, error) {
	set, err := Since(ctx, paths[0], ref)
	if err != nil {
		return false, err
	}
	if !set.Contains(paths[0]) {
		return false, fmt.Errorf("%s is not in a Git repository", paths[0])
	}
	return !set.Touches(paths...), nil
}

// Contains reports whether path is inside the repository.
func (s *Set) Contains(path string) bool { return within(s.root, resolve(path)) }

func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolve returns the absolute path without symbolic links. The end of the path
// may be missing, because a file that something needs can have been deleted.
func resolve(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if target, err := filepath.EvalSymlinks(abs); err == nil {
		return target
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return abs
	}
	return filepath.Join(resolve(parent), filepath.Base(abs))
}
