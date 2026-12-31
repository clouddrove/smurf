package terraform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/clouddrove/smurf/internal/changes"
)

func TestChangedDirs(t *testing.T) {
	roots(t, map[string]string{
		"infra/module":  `module "m" { source = "../../modules/outer" }`,
		"infra/file":    `locals { p = file("${path.module}/../../policies/a.json") }`,
		"infra/dynamic": `locals { p = file("${path.module}/../../shared/${var.env}.json") }`,
		"infra/link":    "",
		"infra/alone":   `module "r" { source = "terraform-aws-modules/vpc/aws" }`,
		"modules/outer": `module "i" { source = "../inner" }`,
		"modules/inner": "", "modules/unused": "", "shared": "", "policies": "",
	})
	put := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil { // #nosec G703 -- fixed test input
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...) // #nosec G204 -- fixed test input
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put("common.txt")
	put("prod.tfvars")
	if err := os.Symlink("../../common.txt", "infra/link/common.tf"); err != nil {
		t.Skip(err)
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "one")

	all, err := ExpandDirs([]string{"infra/*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"infra/alone/new.tf", []string{"infra/alone"}},
		{"modules/inner/new.tf", []string{"infra/module"}},
		{"modules/unused/new.tf", nil},
		{"policies/a.json", []string{"infra/file"}},
		{"policies/b.json", nil},
		{"shared/prod.json", []string{"infra/dynamic"}},
		{"common.txt", []string{"infra/link"}},
		{"prod.tfvars", all},
		{"smurf.yaml", all},
	} {
		t.Run(tc.file, func(t *testing.T) {
			if err := os.WriteFile(tc.file, []byte("changed"), 0o600); err != nil {
				t.Fatal(err)
			}
			set, err := changes.Since(context.Background(), ".", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			changed, unchanged, err := changedDirs(set, all, []string{"prod.tfvars"})
			if err != nil || !reflect.DeepEqual(changed, tc.want) || len(changed)+len(unchanged) != len(all) {
				t.Errorf("changed %v, unchanged %v, err %v, want %v", changed, unchanged, err, tc.want)
			}
			git("clean", "-qfd")
			git("checkout", "-q", ".")
		})
	}

	set, err := changes.Since(context.Background(), ".", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := changedDirs(set, []string{"infra/alone", "infra/typo"}, nil); err == nil {
		t.Error("a missing directory was skipped")
	}
	reports, hasChanges, err := PlanDirs(context.Background(), []string{"infra/alone"}, PlanOptions{ChangedSince: "HEAD"}, 1, false, false)
	if err != nil || hasChanges || len(reports.Directories) != 0 || !reflect.DeepEqual(reports.Unchanged, []string{filepath.Join("infra", "alone")}) {
		t.Errorf("got %+v, %v, %v", reports, hasChanges, err)
	}
	if s := reports.summary("plan"); !strings.Contains(s, "No directory changed") || !strings.Contains(s, "infra/alone") {
		t.Error(s)
	}

	// Deleting a root leaves its resources behind. A module has none itself, and
	// one with another file left is still a root.
	git("rm", "-rq", "infra/file", "modules/unused")
	if err := os.Mkdir("infra/file", 0o700); err != nil { // Git leaves ignored files such as .terraform
		t.Fatal(err)
	}
	set, err = changes.Since(context.Background(), ".", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"infra/*", "./infra/*", "infra/file"} {
		removed, err := removedDirs(set, []string{pattern, "infra/alone"})
		if err != nil || !reflect.DeepEqual(removed, []string{filepath.Join("infra", "file")}) {
			t.Errorf("removedDirs(%s) = %q, %v", pattern, removed, err)
		}
	}
	if s := (&DirReports{Removed: []string{"infra/file"}}).summary("plan"); !strings.Contains(s, "may still run: infra/file") {
		t.Error(s)
	}
}
