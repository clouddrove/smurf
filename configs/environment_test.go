package configs

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const environmentsYAML = `
sdkr:
  imageName: app:dev
  awsECR: true
  dockerHub: true
selm:
  namespace: dev
  releaseName: api
  revision: 3
stf:
  dir: dev
  varFiles: [dev.tfvars]
  vars: {region: eu, version: "1.10", account: 012345678901}
environments:
  prod:
    sdkr:
      awsECR: false
    selm:
      namespace: ${SMURF_TEST_NAMESPACE}
      releaseName: ""
      revision: 0
    stf:
      dir: infra
      varFiles: [prod.tfvars]
      vars: {region: us, replicas: 1.20}
  clear:
    stf: {dir: "", varFiles: [], vars: {}}
  empty:
  nothing:
    sdkr:
    selm:
    stf:
  typo:
    selm: {namspace: x}
  workspace:
    stf: {workspace: x}
`

// load reads yaml with the given --env flag and SMURF_ENV.
func load(t *testing.T, yaml, flag, variable string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "smurf.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SMURF_ENV", variable)
	Environment = flag
	t.Cleanup(func() { Environment = "" })
	return LoadConfig(path)
}

func mustLoad(t *testing.T, yaml, flag, variable string) *Config {
	t.Helper()
	cfg, err := load(t, yaml, flag, variable)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestEnvironment_OverridesOnlyWhatItNames(t *testing.T) {
	t.Setenv("SMURF_TEST_NAMESPACE", "production")
	got := mustLoad(t, environmentsYAML, "prod", "")
	want := Config{
		Sdkr: SdkrConfig{ImageName: "app:dev", DockerHub: true}, // awsECR: false is explicit
		Selm: SelmConfig{Namespace: "production"},               // so are "" and 0
		Stf: StfConfig{Dir: "infra", VarFiles: []string{"prod.tfvars"}, Vars: map[string]string{
			// Numbers keep the text they were written with.
			"region": "us", "version": "1.10", "account": "012345678901", "replicas": "1.20",
		}},
	}
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("got  %+v\nwant %+v", *got, want)
	}

	if got := mustLoad(t, environmentsYAML, "clear", "").Stf; got.Dir != "" || len(got.VarFiles)+len(got.Vars) != 0 {
		t.Errorf("explicit empty values must clear the base: %+v", got)
	}
}

func TestEnvironment_Choice(t *testing.T) {
	base := mustLoad(t, environmentsYAML, "", "")
	if base.Selm.Namespace != "dev" || base.Stf.Dir != "dev" || !base.Sdkr.AwsECR {
		t.Errorf("without an environment the base applies: %+v", base)
	}
	for _, name := range []string{"empty", "nothing"} {
		if got := mustLoad(t, environmentsYAML, name, ""); !reflect.DeepEqual(got, base) {
			t.Errorf("%s changes nothing, got %+v", name, got)
		}
	}
	if got := mustLoad(t, environmentsYAML, "", "prod"); got.Stf.Dir != "infra" {
		t.Errorf("SMURF_ENV was ignored: %+v", got)
	}
	if got := mustLoad(t, environmentsYAML, "clear", "prod"); got.Stf.Dir != "" {
		t.Errorf("--env must win over SMURF_ENV: %+v", got)
	}
}

func TestEnvironment_Errors(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, env, want string }{
		"unknown":        {environmentsYAML, "prd", `unknown environment "prd": smurf.yaml defines clear, empty, nothing, prod, typo, workspace`},
		"none defined":   {"selm: {namespace: x}", "prod", "defines no environments"},
		"misspelled":     {environmentsYAML, "typo", "namspace"},
		"no workspace":   {environmentsYAML, "workspace", "workspace"},
		"base stf typo":  {"stf: {directory: x}", "", "directory"},
		"unset stf.dir":  {"stf: {dir: \"${SMURF_TEST_UNSET}\"}", "", "SMURF_TEST_UNSET"},
		"unknown fields": {"environments: {prod: {helm: {}}}", "prod", "helm"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(t, tc.yaml, tc.env, ""); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// Files from before environments may hold unknown and repeated keys.
func TestLoadConfig_OldFilesLoadAsBefore(t *testing.T) {
	cfg := mustLoad(t, "custom: 1\nselm:\n  unknown: x\n  namespace: a\n  namespace: b\n", "", "")
	if cfg.Selm.Namespace != "b" || !reflect.DeepEqual(cfg.Stf, StfConfig{}) {
		t.Errorf("got %+v", cfg)
	}
}

func TestLoadOptionalConfig(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "smurf.yaml")
	t.Setenv("SMURF_ENV", "")
	if cfg, err := LoadOptionalConfig(missing); err != nil || cfg == nil {
		t.Errorf("stf works without smurf.yaml: %v", err)
	}
	t.Setenv("SMURF_ENV", "prod")
	if _, err := LoadOptionalConfig(missing); err == nil {
		t.Error("a chosen environment needs smurf.yaml")
	}
}

func TestVarAssignments_EnvironmentVariableWins(t *testing.T) {
	t.Setenv("TF_VAR_region", "us")
	got := StfConfig{Vars: map[string]string{"zone": "a", "region": "eu"}}.VarAssignments()
	if want := []string{"region=us", "zone=a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
