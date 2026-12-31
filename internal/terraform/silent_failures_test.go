package terraform

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clouddrove/smurf/configs"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/pterm/pterm"
)

const oneResourceState = `{"version": 4, "terraform_version": "1.5.0", "serial": 1, "lineage": "test", "outputs": {},
 "resources": [{"mode": "managed", "type": "terraform_data", "name": "a",
  "provider": "provider[\"terraform.io/builtin/terraform\"]",
  "instances": [{"schema_version": 0, "attributes": {"id": "x", "input": null, "output": null, "triggers_replace": null}}]}]}`

func needTerraform(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("terraform"); err != nil {
		if os.Getenv("REQUIRE_TERRAFORM") != "" { // set in CI, where a skipped test goes unnoticed
			t.Fatal("terraform is not installed")
		}
		t.Skip("terraform is not installed")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// localBackend writes a configuration that keeps its state in the named file.
func localBackend(t *testing.T, dir, stateFile string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "main.tf"),
		"terraform {\n  backend \"local\" {\n    path = \""+stateFile+"\"\n  }\n}\n\nresource \"terraform_data\" \"a\" {}\n")
}

// initializedDir returns an initialized directory whose state is not in the
// default file.
func initializedDir(t *testing.T) string {
	t.Helper()
	needTerraform(t)
	dir := t.TempDir()
	localBackend(t, dir, "old.tfstate")
	writeFile(t, filepath.Join(dir, "old.tfstate"), oneResourceState)
	if err := Init(dir, false, false); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakeTerraform puts a terraform first in PATH that records its arguments, and
// returns a function that reads the record.
func fakeTerraform(t *testing.T) func() string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	script := `#!/bin/sh
echo "$@" >> "$FAKE_TERRAFORM_LOG"
case "$1" in
version) echo '{"terraform_version": "1.9.0"}' ;;
show) echo '{"format_version": "1.0", "terraform_version": "1.9.0", "values": {"root_module": {}}}' ;;
graph) echo 'digraph {}' ;;
validate) echo '{"format_version": "1.0", "valid": false, "error_count": 2, "diagnostics": [{"severity": "error", "summary": "bad mode", "detail": ""}, {"severity": "error", "summary": "other", "detail": "use four digits"}]}' ;;
state) echo "{\"workspace\": \"$TF_WORKSPACE\"}" ;;
esac
`
	// #nosec G306 -- the fake has to be executable
	if err := os.WriteFile(filepath.Join(bin, "terraform"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_TERRAFORM_LOG", log)
	return func() string {
		data, err := os.ReadFile(log) // #nosec G304 -- path made above
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func TestInit_ForceCopyMigratesState(t *testing.T) {
	dir := initializedDir(t)
	localBackend(t, dir, "new.tfstate")
	opts := configs.InitOptions{Dir: dir, Backend: true, Get: true, MigrateState: true, ForceCopy: true}
	if err := InitWithOptions(opts); err != nil {
		t.Fatal(err)
	}
	state, err := os.ReadFile(filepath.Join(dir, "new.tfstate")) // #nosec G304 -- test directory
	if err != nil || !strings.Contains(string(state), "terraform_data") {
		t.Errorf("state was not copied: %v %s", err, state)
	}
}

func TestInit_MigrateStateWithoutTerminalFails(t *testing.T) {
	dir := initializedDir(t)
	localBackend(t, dir, "new.tfstate")
	err := InitWithOptions(configs.InitOptions{Dir: dir, Backend: true, Get: true, MigrateState: true})
	if err == nil || !strings.Contains(err.Error(), "--force-copy") {
		t.Errorf("err = %v, want one that names --force-copy", err)
	}
}

func TestInit_RejectsReconfigureWithMigrateState(t *testing.T) {
	args := fakeTerraform(t)
	err := InitWithOptions(configs.InitOptions{Dir: t.TempDir(), Reconfigure: true, MigrateState: true})
	if err == nil || !strings.Contains(err.Error(), "cannot be used together") {
		t.Errorf("err = %v, terraform ran with: %s", err, args())
	}
}

func TestInit_FromModuleKeepsBackendOptions(t *testing.T) {
	args := fakeTerraform(t)
	err := InitWithOptions(configs.InitOptions{
		Dir: t.TempDir(), FromModule: "./src", Reconfigure: true, BackendConfig: []string{"key=value"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-from-module=./src", "-backend=false", "-reconfigure", "-backend-config=key=value"} {
		if !strings.Contains(args(), want) {
			t.Errorf("%s was not passed: %s", want, args())
		}
	}
}

func TestStateRm(t *testing.T) {
	dir := initializedDir(t)
	if err := StateRm(dir, []string{"terraform_data.missing"}, false, false); err == nil {
		t.Error("removing an unknown address must fail")
	}
	if err := StateRm(dir, []string{"terraform_data.a"}, true, false); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "terraform.tfstate.backup.*"))
	if len(backups) != 1 {
		t.Fatalf("backups = %v, want one", backups)
	}
	backup, err := os.ReadFile(backups[0])
	if err != nil || !strings.Contains(string(backup), "terraform_data") {
		t.Errorf("backup does not hold the state: %v %s", err, backup)
	}
}

func TestStateRm_StopsWhenBackupFails(t *testing.T) {
	args := fakeTerraform(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a directory needs the x bit
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	if err := StateRm(dir, []string{"terraform_data.a"}, true, false); err == nil {
		t.Error("a failed backup must be an error")
	}
	if strings.Contains(args(), "state rm") {
		t.Errorf("removed without a backup: %s", args())
	}
}

func TestStateCommandsUseCallersEnvironment(t *testing.T) {
	fakeTerraform(t)
	t.Setenv("TF_WORKSPACE", "prod")
	pulled, err := pullRemoteState(t.TempDir())
	if err != nil || !strings.Contains(string(pulled), "prod") {
		t.Errorf("state pull lost TF_WORKSPACE: %v %s", err, pulled)
	}
	out, err := runTerraformCommand(t.TempDir(), "state", "pull")
	if err != nil || !strings.Contains(string(out), "prod") {
		t.Errorf("state push did not use the terraform in PATH: %v %s", err, out)
	}
}

func TestLockFlagReachesTerraform(t *testing.T) {
	for name, run := range map[string]func(dir string) error{
		"refresh": func(dir string) error { return Refresh(nil, nil, false, dir, false) },
		"apply":   func(dir string) error { return Apply(false, nil, nil, false, dir, nil, "", false) },
		"destroy": func(dir string) error { return Destroy(false, false, dir, nil, nil, false) },
	} {
		t.Run(name, func(t *testing.T) {
			args := fakeTerraform(t)
			if err := run(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(args(), "-lock=false") {
				t.Errorf("-lock=false was not passed: %s", args())
			}
		})
	}
}

func TestVisibleAttributes(t *testing.T) {
	resource := &tfjson.StateResource{
		AttributeValues: map[string]interface{}{
			"id":       "i-1",
			"password": "hunter2",
			"config":   map[string]interface{}{"user": "bob", "key": "hunter2"},
			"list":     []interface{}{"open", "hunter2"},
		},
		SensitiveValues: json.RawMessage(`{"password": true, "config": {"key": true}, "list": [false, true]}`),
	}
	got, _ := json.Marshal(visibleAttributes(resource))
	want := `{"config":{"key":"[sensitive value hidden]","user":"bob"},"id":"i-1",` +
		`"list":["open","[sensitive value hidden]"],"password":"[sensitive value hidden]"}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if maskSensitive("hunter2", true) != sensitiveHidden {
		t.Error("a sensitive output must be hidden")
	}
}

func TestFormat_ReportsBrokenFile(t *testing.T) {
	needTerraform(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".terraform"), 0o700); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, "good.tf")
	writeFile(t, good, "locals {\na = 1\n}\n")
	writeFile(t, filepath.Join(dir, ".terraform", "module.tf"), "locals {\n")
	if err := Format(dir, true, 0); err != nil {
		t.Errorf("a broken file under .terraform must be ignored: %v", err)
	}

	writeFile(t, good, "locals {\na = 1\n}\n")
	writeFile(t, filepath.Join(dir, "broken.tf"), "locals {\n")
	if err := Format(dir, true, 0); err == nil {
		t.Error("a syntax error must fail")
	}
	if err := Format(dir, true, time.Nanosecond); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("files skipped by the timeout must fail, got %v", err)
	}
	content, _ := os.ReadFile(good) // #nosec G304 -- test directory
	if string(content) != "locals {\n  a = 1\n}\n" {
		t.Errorf("the good file was not formatted: %q", content)
	}
}

func TestRefresh_EmptyState(t *testing.T) {
	needTerraform(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.tf"), "locals {}\n")
	if err := Refresh(nil, nil, true, dir, false); err != nil {
		t.Fatal(err)
	}
}

// stdoutOf returns what run writes to stdout, logs included.
func stdoutOf(t *testing.T, run func() error) (string, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "stdout")
	stdout, oldLog := os.Stdout, logOutput
	out, err := os.Create(file) // #nosec G304 -- path made above
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, logOutput = out, out
	pterm.SetDefaultOutput(out)
	defer func() {
		os.Stdout, logOutput = stdout, oldLog
		pterm.SetDefaultOutput(stdout)
	}()
	runErr := run()
	_ = out.Close()
	content, err := os.ReadFile(file) // #nosec G304 -- path made above
	if err != nil {
		t.Fatal(err)
	}
	return string(content), runErr
}

func TestStatePull_PrintsOnlyTheState(t *testing.T) {
	fakeTerraform(t)
	out, err := stdoutOf(t, func() error { return StatePull(t.TempDir(), false) })
	if err != nil || !json.Valid([]byte(out)) {
		t.Errorf("not JSON: %s, %v", out, err)
	}
}

// "stf graph | dot" failed on the log lines around the graph.
func TestGraph_PrintsOnlyTheGraph(t *testing.T) {
	fakeTerraform(t)
	out, err := stdoutOf(t, func() error { return Graph(t.TempDir(), false) })
	if err != nil || strings.TrimSpace(out) != "digraph {}" {
		t.Errorf("got %q, %v", out, err)
	}
}

// Many provider errors have only a summary, which was dropped, so the user saw
// "Error: " and the AI saw only the number of errors.
func TestValidate_ShowsTheSummary(t *testing.T) {
	fakeTerraform(t)
	var prompt string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		prompt = string(body)
	}))
	t.Cleanup(server.Close)
	t.Setenv("OPENAI_BASE_URL", server.URL)
	t.Setenv("SMURF_AI_NO_CACHE", "1")

	out, err := stdoutOf(t, func() error { return Validate(t.TempDir(), true) })
	if err == nil || !strings.Contains(out, "bad mode") || !strings.Contains(out, "use four digits") {
		t.Errorf("got %q, %v", out, err)
	}
	if !strings.Contains(prompt, "bad mode") {
		t.Errorf("the AI was not told the cause: %s", prompt)
	}
}

// The JSON that Terraform prints for its outputs has the sensitive values in it.
func TestOutput_HidesSensitiveValues(t *testing.T) {
	needTerraform(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.tf"), "output \"name\" {\n  value = \"web\"\n}\noutput \"password\" {\n  value     = \"hunter2secret\"\n  sensitive = true\n}\n")
	if err := Init(dir, false, false); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"table", "json"} {
		out, err := stdoutOf(t, func() error { return Output(dir, format, nil, nil, false) })
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "hunter2secret") {
			t.Errorf("%s output shows a sensitive value:\n%s", format, out)
		}
		if !strings.Contains(out, "web") || !strings.Contains(out, sensitiveHidden) {
			t.Errorf("%s output lacks an output:\n%s", format, out)
		}
	}
}
