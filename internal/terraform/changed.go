package terraform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/changes"
)

// changedDirs splits dirs into those that differ from ref and the rest.
func changedDirs(ctx context.Context, dirs, varFiles []string, ref string) (changed, unchanged []string, err error) {
	set, err := changes.Since(ctx, dirs[0], ref)
	if err != nil {
		return nil, nil, err
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err != nil {
			return nil, nil, err // skipping it would hide a typo
		}
		if !set.Contains(dir) {
			return nil, nil, fmt.Errorf("%s is in another Git repository than %s, so --changed-since cannot compare it", dir, dirs[0])
		}
		// smurf.yaml can hold variables for every directory.
		if set.Touches(append(inputs(dir, varFiles), configs.FileName)...) {
			changed = append(changed, dir)
		} else {
			unchanged = append(unchanged, dir)
		}
	}
	return changed, unchanged, nil
}

// localPath matches a quoted path to something outside the directory, as in
// source = "../modules/vpc" or file("${path.module}/../policy.json").
var localPath = regexp.MustCompile(`"(?:\$\{path\.(?:module|root)\}/)?(\.\.?(?:/[^"]*)?)"|"\$\{path\.(?:module|root)\}/([^"]*)"`)

// inputs returns the paths that a plan of dir reads: the directory, the local
// modules and files it names, theirs in turn, and the variable files.
func inputs(dir string, varFiles []string) []string {
	seen := map[string]bool{}
	var paths []string
	for next := []string{dir}; len(next) > 0; next = next[1:] {
		path := filepath.Clean(next[0])
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
			next = append(next, references(path)...)
		}
	}
	for _, f := range varFiles {
		paths = append(paths, f)
		if !filepath.IsAbs(f) {
			paths = append(paths, filepath.Join(dir, f)) // see resolveFile
		}
	}
	return paths
}

// references returns the local paths that the Terraform files in dir name, and
// what dir links to. It returns nothing for a file, or something that is gone.
func references(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if e.Type()&os.ModeSymlink != 0 {
			paths = append(paths, full) // changes resolves it to the file it points to
		}
		if !strings.HasSuffix(e.Name(), ".tf") && !strings.HasSuffix(e.Name(), ".tf.json") {
			continue
		}
		body, err := os.ReadFile(full) // #nosec G304 G703 -- Terraform files of the chosen directory
		if err != nil {
			continue
		}
		for _, m := range localPath.FindAllStringSubmatch(string(body), -1) {
			paths = append(paths, filepath.Join(dir, untilExpression(m[1]+m[2])))
		}
	}
	return paths
}

// untilExpression cuts a path before the part that holds a ${...}, whose value
// only Terraform knows.
func untilExpression(path string) string {
	before, _, found := strings.Cut(path, "${")
	if !found {
		return path
	}
	return before[:strings.LastIndex(before, "/")+1]
}
