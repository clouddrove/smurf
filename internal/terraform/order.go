package terraform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// dirGraph holds, for each absolute directory, the ones it depends on.
type dirGraph map[string][]string

// newDirGraph resolves stf.dependsOn. A directory that does not exist is an
// error, because a misspelled one would silently change the order.
func newDirGraph(dependsOn map[string][]string) (dirGraph, error) {
	graph := dirGraph{}
	for dir, needs := range dependsOn {
		paths := append([]string{dir}, needs...)
		for i, path := range paths {
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				return nil, fmt.Errorf("stf.dependsOn names %q, which is not a directory", path)
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				return nil, fmt.Errorf("failed to resolve %s: %w", path, err)
			}
			paths[i] = abs
		}
		graph[paths[0]] = append(graph[paths[0]], paths[1:]...)
	}
	return graph, nil
}

// reaches reports whether from depends on to, also through other directories.
func (g dirGraph) reaches(from, to string) bool {
	seen := map[string]bool{}
	var visit func(string) bool
	visit = func(dir string) bool {
		return slices.ContainsFunc(g[dir], func(need string) bool {
			if need == to {
				return true
			}
			if seen[need] {
				return false
			}
			seen[need] = true
			return visit(need)
		})
	}
	return visit(from)
}

// among returns, for each of dirs, which of the others it depends on.
func (g dirGraph) among(dirs []string) (map[string][]string, error) {
	abs := make([]string, len(dirs))
	for i, dir := range dirs {
		var err error
		if abs[i], err = filepath.Abs(dir); err != nil {
			return nil, fmt.Errorf("failed to resolve %s: %w", dir, err)
		}
	}
	needs := map[string][]string{}
	for i, dir := range dirs {
		for j, other := range dirs {
			if g.reaches(abs[i], abs[j]) {
				needs[dir] = append(needs[dir], other)
			}
		}
	}
	return needs, nil
}

// orderDirs sorts the directories so that each comes after those it needs, and
// otherwise keeps their order. It also returns what each one needs. With reverse,
// as for destroy, a directory needs those that depend on it to be gone.
func orderDirs(dirs []string, dependsOn map[string][]string, reverse bool) ([]string, map[string][]string, error) {
	graph, err := newDirGraph(dependsOn)
	if err != nil {
		return nil, nil, err
	}
	for dir := range graph {
		if graph.reaches(dir, dir) {
			return nil, nil, fmt.Errorf("stf.dependsOn has a circle: %s depends on itself", dir)
		}
	}
	if reverse {
		graph = graph.reversed()
	}
	needs, err := graph.among(dirs)
	if err != nil {
		return nil, nil, err
	}

	var ordered []string
	for left := slices.Clone(dirs); len(left) > 0; {
		// Without a circle there is always a directory that needs none of the others.
		next := slices.IndexFunc(left, func(dir string) bool {
			return !slices.ContainsFunc(needs[dir], func(need string) bool { return slices.Contains(left, need) })
		})
		ordered = append(ordered, left[next])
		left = slices.Delete(left, next, next+1)
	}
	return ordered, needs, nil
}

func (g dirGraph) reversed() dirGraph {
	r := dirGraph{}
	for dir, needs := range g {
		for _, need := range needs {
			r[need] = append(r[need], dir)
		}
	}
	return r
}

const dirDone = "done"

// InOrder calls run for every directory that the patterns match, one after the
// other, in the order that dependsOn asks for. When one fails, those that need
// it are skipped and the others still run.
func InOrder(patterns []string, dependsOn map[string][]string, reverse bool, run func(dir string) error) error {
	dirs, err := ExpandDirs(patterns)
	if err != nil {
		return err
	}
	dirs, needs, err := orderDirs(dirs, dependsOn, reverse)
	if err != nil {
		return err
	}
	Step("Directories, in this order: %s", strings.Join(dirs, ", "))

	outcome := map[string]string{}
	for _, dir := range dirs {
		fmt.Printf("\n=== %s ===\n", dir)
		blocker := slices.IndexFunc(needs[dir], func(need string) bool { return outcome[need] != dirDone })
		if blocker >= 0 {
			outcome[dir] = "skipped, because of " + needs[dir][blocker]
			Warn("Skipped, because %s is not done.", needs[dir][blocker])
			continue
		}
		outcome[dir] = outcomeOf(run(dir))
	}

	fmt.Println()
	failed := 0
	for _, dir := range dirs {
		Info("%s: %s", dir, outcome[dir])
		if outcome[dir] != dirDone {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d directories are not done", failed, len(dirs))
	}
	return nil
}

func outcomeOf(err error) string {
	switch {
	case err == nil:
		return dirDone
	case errors.Is(err, ErrOperationCancelled):
		return "not approved"
	}
	Error("%v", err)
	return "failed"
}
