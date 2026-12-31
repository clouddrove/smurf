package stf

import (
	"os"
	"reflect"
	"testing"

	"github.com/spf13/cobra"
)

func TestApplyConfig_FlagsReplaceTheirSetting(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SMURF_ENV", "prod")
	const yaml = "environments: {prod: {stf: {dir: infra, varFiles: [prod.tfvars], vars: {region: eu}}}}"
	if err := os.WriteFile("smurf.yaml", []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}

	type values struct {
		dir         string
		files, vars []string
	}
	for name, tc := range map[string]struct {
		flags []string
		want  values
	}{
		"nothing given": {nil, values{"infra", []string{"prod.tfvars"}, []string{"region=eu"}}},
		"dir":           {[]string{"--dir=x"}, values{"x", []string{"prod.tfvars"}, []string{"region=eu"}}},
		"var":           {[]string{"--var=a=1"}, values{"infra", []string{"prod.tfvars"}, []string{"a=1"}}},
		// The variables of smurf.yaml would win over the file given as a flag.
		"var-file": {[]string{"--var-file=f"}, values{"infra", []string{"f"}, []string{}}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &cobra.Command{Use: "plan"}
			dir := c.Flags().String("dir", ".", "")
			files := c.Flags().StringArray("var-file", []string{}, "")
			vars := c.Flags().StringArray("var", []string{}, "")
			if err := c.ParseFlags(tc.flags); err != nil {
				t.Fatal(err)
			}
			if err := applyConfig(c, nil); err != nil {
				t.Fatal(err)
			}
			if got := (values{*dir, *files, *vars}); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRejectExpandedGlob(t *testing.T) {
	c := &cobra.Command{Use: "plan"}
	c.Flags().StringArray("dir", []string{"."}, "")
	if err := rejectExpandedGlob(c, []string{"x"}); err != nil {
		t.Errorf("without --dir an argument is ignored as before: %v", err)
	}
	if err := c.ParseFlags([]string{"--dir", "infra/a"}); err != nil {
		t.Fatal(err)
	}
	if rejectExpandedGlob(c, []string{"infra/b"}) == nil {
		t.Error("infra/b would be left out without a word")
	}
}

func TestApplyConfig_PatternNeedsDir(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("smurf.yaml", []byte("stf: {dir: 'infra/*'}"), 0o600); err != nil {
		t.Fatal(err)
	}
	one, several := &cobra.Command{Use: "show"}, &cobra.Command{Use: "plan"}
	one.Flags().String("dir", ".", "")
	several.Flags().StringArray("dir", []string{"."}, "")
	if applyConfig(one, nil) == nil {
		t.Error("a command for one directory accepts a pattern")
	}
	if err := applyConfig(several, nil); err != nil {
		t.Error(err)
	}
	if err := one.ParseFlags([]string{"--dir=infra/a"}); err != nil {
		t.Fatal(err)
	}
	if err := applyConfig(one, nil); err != nil {
		t.Errorf("--dir does not replace the pattern: %v", err)
	}
}
