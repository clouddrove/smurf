package terraform

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Several directories each keep their saved plan inside, all under one name.

func checkPlanName(name string) error {
	if name != filepath.Base(name) || name == "." || name == ".." {
		return fmt.Errorf("with several directories, the plan file is saved in each of them, so it must be a plain name such as tfplan, not %q", name)
	}
	return nil
}

// clearSavedPlans removes the plans of an earlier run. If a directory is skipped
// or its plan fails now, an old one must not be there to be applied.
func clearSavedPlans(patterns []string, name string) error {
	if name == "" {
		return nil
	}
	if err := checkPlanName(name); err != nil {
		return err
	}
	dirs, err := ExpandDirs(patterns)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if !isPlanFile(path) {
			return fmt.Errorf("%s exists and is not a plan, choose another name for --out", path)
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("failed to remove the old plan: %w", err)
		}
	}
	return nil
}

// isPlanFile reports whether a file is a zip archive, as every saved plan is.
func isPlanFile(path string) bool {
	f, err := os.Open(path) // #nosec G304 -- in a directory the user chose
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	magic := make([]byte, 4)
	_, err = io.ReadFull(f, magic)
	return err == nil && bytes.Equal(magic, []byte("PK\x03\x04"))
}

// CheckSavedPlans returns an error if none of the directories has the plan.
func CheckSavedPlans(patterns []string, name string) error {
	if err := checkPlanName(name); err != nil {
		return err
	}
	dirs, err := ExpandDirs(patterns)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return nil
		}
	}
	return fmt.Errorf("no directory has a saved plan %s: run plan with --out %s first", name, name)
}

// SavedPlan returns the path of the plan that dir holds, or "". Then there is
// nothing to do, because plan --changed-since saves none for an unchanged directory.
func SavedPlan(dir, name string) (string, error) {
	path, err := filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		Warn("No saved plan, so nothing is applied here.")
		return "", nil
	}
	return path, nil
}
