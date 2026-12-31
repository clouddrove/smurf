package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/clouddrove/smurf/configs"
)

// deploy wrote the new image tag into selm.fileName but never passed that file
// to Helm, so the release kept its old image.
func TestHelmValues(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("chart", 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"chart/values.yaml", "prod.yaml", "secrets.yaml"} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		more   []string
		main   string
		files  []string
		failed bool
	}{
		{"", nil, "chart/values.yaml", nil, false}, // Helm reads it by itself
		{"values.yaml", nil, "chart/values.yaml", nil, false},
		{"prod.yaml", []string{"secrets.yaml"}, "prod.yaml", []string{"prod.yaml", "secrets.yaml"}, false},
		{"", []string{"secrets.yaml"}, "chart/values.yaml", []string{"secrets.yaml"}, false},
		{"", []string{"nope.yaml"}, "", nil, true},
	} {
		main, files, err := helmValues(configs.SelmConfig{ChartName: "chart", FileName: tc.name, ValuesFiles: tc.more})
		if main != tc.main || !slices.Equal(files, tc.files) || (err != nil) != tc.failed {
			t.Errorf("%+v: got %q, %v, %v", tc, main, files, err)
		}
	}
}

func TestSetValuesImage(t *testing.T) {
	const repo, tag = "localhost:5055/app", "1.10"
	for name, tc := range map[string]struct{ in, want string }{
		"only the top-level image": {
			"# chart\nimage:\n  repository: old # the app\n  pullPolicy: Always\n  tag: v0\n\n\nsidecar:\n    image:\n        repository: envoy\n        tag: v9\n",
			"# chart\nimage:\n  repository: localhost:5055/app # the app\n  pullPolicy: Always\n  tag: \"1.10\"\n\n\nsidecar:\n    image:\n        repository: envoy\n        tag: v9\n",
		},
		"missing tag keeps the other keys": {
			"image:\n    # where from\n    repository: old\n    pullPolicy: Always\nx: 1\n",
			"image:\n    tag: \"1.10\"\n    # where from\n    repository: localhost:5055/app\n    pullPolicy: Always\nx: 1\n",
		},
		"no final newline": {
			"image:\n  repository: old\n  tag: v0",
			"image:\n  repository: localhost:5055/app\n  tag: \"1.10\"",
		},
		"no image and no final newline": {
			"sidecar:\n  image:\n    tag: v9",
			"sidecar:\n  image:\n    tag: v9\n\nimage:\n  repository: localhost:5055/app\n  tag: \"1.10\"\n",
		},
		"empty image": {
			"image:\nx: 1\n",
			"image:\n  repository: localhost:5055/app\n  tag: \"1.10\"\nx: 1\n",
		},
		"empty tag with a comment": {
			"image:\n  repository: old\n  tag: # set by CI\n",
			"image:\n  repository: localhost:5055/app\n  tag: \"1.10\" # set by CI\n",
		},
		"empty file":    {"", "image:\n  repository: localhost:5055/app\n  tag: \"1.10\"\n"},
		"only comments": {"# none\n", "# none\n\nimage:\n  repository: localhost:5055/app\n  tag: \"1.10\"\n"},
		"flow style": {
			"# chart\nimage: {tag: v0, pullPolicy: Always}\nx: 1 # one\n",
			"# chart\nimage: {tag: \"1.10\", pullPolicy: Always, repository: 'localhost:5055/app'}\nx: 1 # one\n",
		},
		"anchor in use": {
			"image:\n  repository: old\n  tag: &tag v0\njob: *tag\n",
			"image:\n  repository: localhost:5055/app\n  tag: &tag \"1.10\"\njob: *tag\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := setValuesImage([]byte(tc.in), repo, tag)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
	for name, in := range map[string]string{
		"image is a string": "image: nginx\n",
		"image twice":       "image:\n  tag: a\nimage:\n  tag: b\n",
		"a list":            "- a\n",
	} {
		if got, err := setValuesImage([]byte(in), repo, tag); err == nil {
			t.Errorf("%s: got %q, want an error", name, got)
		}
	}
}

// charts/values.yaml beside charts/api was updated instead of the chart's own.
func TestGetValuesFilePath(t *testing.T) {
	charts := t.TempDir()
	chart := filepath.Join(charts, "api")
	writeFile(t, filepath.Join(charts, "values.yaml"), "")
	writeFile(t, filepath.Join(chart, "values.yaml"), "")
	writeFile(t, filepath.Join(chart, "prod.yaml"), "")
	writeFile(t, filepath.Join(charts, "shared.yaml"), "")

	for fileName, want := range map[string]string{
		"":            filepath.Join(chart, "values.yaml"),
		"values.yaml": filepath.Join(chart, "values.yaml"),
		"prod.yaml":   filepath.Join(chart, "prod.yaml"),
		"shared.yaml": filepath.Join(charts, "shared.yaml"),
	} {
		got, err := findValuesFile(fileName, chart)
		if err != nil || got != want {
			t.Errorf("fileName %q: got %q, %v, want %q", fileName, got, err, want)
		}
	}
	if _, err := findValuesFile("nope.yaml", chart); err == nil {
		t.Error("a missing file must be an error")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { // #nosec G703 -- a path this test made
		t.Fatal(err)
	}
}

func TestEnabledRegistries(t *testing.T) {
	got := enabledRegistries(configs.SdkrConfig{DockerHub: true, AwsECR: true})
	if strings.Join(got, ", ") != "awsECR, dockerHub" {
		t.Errorf("got %v, want the order deploy uses", got)
	}
}

func TestDeployKeepsHubCredentialsFromOtherRegistries(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir()) // never the logins of this machine
	cfg := &configs.Config{Sdkr: configs.SdkrConfig{ImageName: "ghcr.io/o/app:v1"}}
	_, _, err := handleDockerHubPush(cfg, 0)
	if err == nil || !strings.Contains(err.Error(), "ghcrRepo: true") {
		t.Errorf("handleDockerHubPush() = %v, want ghcrRepo suggested", err)
	}
}

// The image was built as app:v1 but pushed from its full name, which could be
// an older image.
func TestDeployBuildsEcrImageUnderItsFullName(t *testing.T) {
	const image = "123456789012.dkr.ecr.us-east-1.amazonaws.com/team/app:v1"
	var built string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/build") {
			built = r.URL.Query().Get("t")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Id":"sha256:0123456789abcdef","Config":{}}`))
	}))
	defer daemon.Close()

	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("DOCKER_HOST", "tcp://"+daemon.Listener.Addr().String())
	t.Setenv("PATH", dir) // no docker CLI, so the classic builder runs
	t.Setenv("HOME", dir)
	for _, name := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_PROFILE", "AWS_CONFIG_FILE",
		"AWS_SHARED_CREDENTIALS_FILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI",
		"AWS_CONTAINER_CREDENTIALS_FULL_URI"} {
		t.Setenv(name, "")
	}
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	writeFile(t, "Dockerfile", "FROM scratch\n")

	// The push stops for lack of credentials, after the build.
	if _, _, err := handleECRPush(&configs.Config{Sdkr: configs.SdkrConfig{ImageName: image}}, time.Minute); err == nil {
		t.Error("the push must fail without AWS credentials")
	}
	if built != image {
		t.Errorf("built %q, want %q", built, image)
	}
}

func TestEntrypointArguments(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("needs bash")
	}
	script, err := os.ReadFile("../entrypoint.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "smurf")
	writeFile(t, fake, "#!/bin/sh\nfor a in \"$@\"; do echo \"[$a]\"; done\n")
	if err := os.Chmod(fake, 0o700); err != nil { // #nosec G302 -- a script this test runs
		t.Fatal(err)
	}
	entrypoint := filepath.Join(dir, "entrypoint.sh")
	writeFile(t, entrypoint, strings.ReplaceAll(string(script), "/usr/local/bin/smurf", fake))

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"none":                {nil, ""},
		"list":                {[]string{"stf", "plan", "--dir", "a b"}, "[stf]\n[plan]\n[--dir]\n[a b]\n"},
		"empty value":         {[]string{"stf", "plan", "--var", "", "--dir", "x"}, "[stf]\n[plan]\n[--var]\n[]\n[--dir]\n[x]\n"},
		"unset input":         {[]string{"stf", "plan", "", ""}, "[stf]\n[plan]\n"},
		"one string":          {[]string{"stf plan --set *"}, "[stf]\n[plan]\n[--set]\n[*]\n"},
		"tool and one string": {[]string{"stf", "plan --dir x"}, "[stf]\n[plan]\n[--dir]\n[x]\n"},
		"shell":               {[]string{"sh", "-c", "echo ok"}, "ok\n"},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr strings.Builder
			c := exec.Command(bash, append([]string{entrypoint}, tc.args...)...) // #nosec G204 -- fixed test input
			c.Stderr = &stderr
			c.Env = []string{"PATH=" + os.Getenv("PATH")}
			out, err := c.Output()
			if err != nil || string(out) != tc.want {
				t.Errorf("got %q, %v, want %q", out, err, tc.want)
			}
			if stderr.String() != "" {
				t.Errorf("printed %q, and arguments may hold secrets", stderr.String())
			}
		})
	}
}
