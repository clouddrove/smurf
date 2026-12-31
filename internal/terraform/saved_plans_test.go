package terraform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSavedPlans(t *testing.T) {
	t.Chdir(t.TempDir())
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"a", "b"} {
		write(dir+"/main.tf", "")
	}
	write("a/tfplan", "PK\x03\x04 old")
	dirs := []string{"a", "b"}

	if err := CheckSavedPlans(dirs, "tfplan"); err != nil {
		t.Error(err)
	}
	if path, err := SavedPlan("b", "tfplan"); path != "" || err != nil {
		t.Errorf("b has no plan: %q, %v", path, err)
	}
	if err := clearSavedPlans(dirs, "tfplan"); err != nil {
		t.Error(err)
	}
	if err := CheckSavedPlans(dirs, "tfplan"); err == nil {
		t.Error("the old plan can still be applied")
	}
	// A name that is taken by something else must not be removed.
	if err := clearSavedPlans(dirs, "main.tf"); err == nil {
		t.Error("main.tf was taken for a plan")
	}
	if _, err := os.Stat("a/main.tf"); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"../tfplan", "/tmp/tfplan", ".."} {
		if clearSavedPlans(dirs, bad) == nil || CheckSavedPlans(dirs, bad) == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}
