package sdkr

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/clouddrove/smurf/cmd"
	"github.com/clouddrove/smurf/configs"
)

func TestCommandsThatMustFail(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir()) // never the logins of this machine
	t.Chdir(t.TempDir())
	for name, tc := range map[string]struct{ args, want string }{
		"unknown push target":        {"push ecr app:v1", "unknown command"},
		"empty --fail-on":            {"scan app:v1 --fail-on=", "--fail-on needs a severity"},
		"hub push elsewhere":         {"push hub ghcr.io/o/app:v1", "provision-ghcr"},
		"hub provision elsewhere":    {"provision-hub ghcr.io/o/app:v1", "provision-ghcr"},
		"gcp short name, no project": {"push gcp app:v1", "project ID is required"},
		"gcp push elsewhere":         {"push gcp ghcr.io/o/app:v1 --project-id p", "not a Google registry"},
	} {
		t.Run(name, func(t *testing.T) {
			configs.ProjectID = "" // cobra keeps flag values between runs
			cmd.RootCmd.SetArgs(append([]string{"sdkr"}, strings.Fields(tc.args)...))
			if err := cmd.RootCmd.Execute(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// fakeDocker starts a daemon that accepts everything, with a login for host,
// and returns the image calls it gets.
func fakeDocker(t *testing.T, host string) *[]string {
	t.Helper()
	calls := &[]string{}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/build") {
			*calls = append(*calls, "build "+query.Get("t"))
		} else if _, call, ok := strings.Cut(r.URL.Path, "/images/"); ok && r.Method != http.MethodGet {
			*calls = append(*calls, strings.Join(strings.Fields(r.Method+" "+call+" "+query.Get("repo")+" "+query.Get("tag")), " "))
		}
		if r.Method == http.MethodDelete {
			_, _ = w.Write([]byte("[]"))
		} else {
			_, _ = w.Write([]byte(`{"Id":"sha256:0123456789abcdef","Config":{}}`))
		}
	}))
	t.Cleanup(daemon.Close)

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DOCKER_HOST", "tcp://"+daemon.Listener.Addr().String())
	if err := os.Mkdir(filepath.Join(home, ".docker"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `{"auths":{"` + host + `":{"auth":"` + base64.StdEncoding.EncodeToString([]byte("user:fake")) + `"}}}`
	if err := os.WriteFile(filepath.Join(home, ".docker", "config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return calls
}

// push gcp sent a short name to docker.io, and --delete removed :latest.
func TestPushToGoogle(t *testing.T) {
	const google = "us-central1-docker.pkg.dev"
	calls := fakeDocker(t, google)
	configs.DeleteAfterPush = true
	t.Cleanup(func() { configs.DeleteAfterPush = false })

	full := google + "/p/repo/app"
	for imageRef, want := range map[string][]string{
		"repo/app:v1": {"POST repo/app:v1/tag " + full + " v1", "POST " + full + "/push v1", "DELETE repo/app:v1", "DELETE " + full + ":v1"},
		full + ":v2":  {"POST " + full + "/push v2", "DELETE " + full + ":v2"},
	} {
		*calls = nil
		image, err := NewImageRegistry("p", false, false).ParseImageReference(imageRef)
		if err != nil {
			t.Fatal(err)
		}
		if err := pushToGoogle(image); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(*calls, want) {
			t.Errorf("%s: got %q, want %q", imageRef, *calls, want)
		}
	}
}

// Without an argument this refused credentials set in the environment, and
// without --context it built from an empty path.
func TestProvisionGcpFromConfig(t *testing.T) {
	calls := fakeDocker(t, "gcr.io")
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir) // no docker CLI, so the classic builder runs
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/key.json")
	for name, content := range map[string]string{
		"smurf.yaml": "sdkr:\n  imageName: gcr.io/p/app:v1\n",
		"Dockerfile": "FROM scratch\n",
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cmd.RootCmd.SetArgs([]string{"sdkr", "provision-gcp", "--yes"})
	if err := cmd.RootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	want := []string{"build app:v1", "POST app:v1/tag gcr.io/p/app v1", "POST gcr.io/p/app/push v1"}
	if !slices.Equal(*calls, want) {
		t.Errorf("got %q, want %q", *calls, want)
	}
}

// smurf.yaml was ignored as soon as the image was an argument, or one of the two
// Docker Hub variables was set.
func TestCredentialsFromConfigWithImageArgument(t *testing.T) {
	t.Chdir(t.TempDir())
	config := `sdkr:
  docker_username: bob
  docker_password: from-file
  google_application_credentials: /key.json
  provisionAcrSubscriptionID: sub
  provisionAcrResourceGroup: group
  provisionAcrRegistryName: registry
`
	if err := os.WriteFile(configs.FileName, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1") // the build fails, after the credentials are checked
	t.Setenv("PATH", t.TempDir())
	run := func(args ...string) string {
		cmd.RootCmd.SetArgs(append([]string{"sdkr"}, args...))
		err := cmd.RootCmd.Execute()
		if err == nil {
			t.Fatalf("%v: want an error", args)
		}
		return err.Error()
	}

	for _, args := range [][]string{{"provision-hub", "o/app:v1"}, {"push", "hub", "o/app:v1"}} {
		t.Setenv("DOCKER_USERNAME", "")
		t.Setenv("DOCKER_PASSWORD", "from-env")
		if got := run(args...); strings.Contains(got, "credentials") {
			t.Errorf("%v: %s", args, got)
		}
		if os.Getenv("DOCKER_USERNAME") != "bob" || os.Getenv("DOCKER_PASSWORD") != "from-env" {
			t.Errorf("%v: the environment must win and the file must fill the rest", args)
		}
	}
	// The images are refused after the file is read, so no cloud is contacted.
	for _, args := range [][]string{{"provision-acr", "app:v1"}, {"push", "az", ":v1"}} {
		configs.SubscriptionID, configs.ResourceGroup, configs.RegistryName = "", "", "flag"
		t.Cleanup(func() { configs.SubscriptionID, configs.ResourceGroup, configs.RegistryName = "", "", "" })
		_ = run(args...)
		if configs.SubscriptionID != "sub" || configs.ResourceGroup != "group" || configs.RegistryName != "flag" {
			t.Errorf("%v: got %q %q %q", args, configs.SubscriptionID, configs.ResourceGroup, configs.RegistryName)
		}
	}
	for _, args := range [][]string{{"provision-gcp", "ghcr.io/o/app:v1"}, {"push", "gcp", "ghcr.io/o/app:v1"}} {
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		_ = run(args...)
		if got := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); got != "/key.json" {
			t.Errorf("%v: got %q", args, got)
		}
	}
}

// With only GITHUB_TOKEN, as in GitHub Actions, the error was about smurf.yaml.
func TestProvisionGHCR_NamesMissingCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GITHUB_USERNAME", "")
	t.Setenv("GITHUB_TOKEN", "x")
	cmd.RootCmd.SetArgs([]string{"sdkr", "provision-ghcr", "ghcr.io/o/app:v1"})
	if err := cmd.RootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "missing required GHCR credentials") {
		t.Errorf("got %v", err)
	}
}
