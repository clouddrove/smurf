package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ecr"
)

func TestCheckHubImage(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir()) // never the logins of this machine
	for _, image := range []string{"app:v1", "me/app:v1", "docker.io/me/app", "localhost:5055/app:v1", "registry.example.com/app:v1"} {
		if err := CheckHubImage(image); err != nil {
			t.Errorf("%s: %v", image, err)
		}
	}
	for image, command := range map[string]string{
		"ghcr.io/o/app:v1":        "provision-ghcr",
		"reg.azurecr.io/app:v1":   "push az",
		"gcr.io/p/app:v1":         "push gcp",
		"eu.gcr.io/p/app:v1":      "push gcp",
		"x-docker.pkg.dev/p/r/a":  "push gcp",
		ownRegistry + "/app:v1":   "push aws",
		"INVALID/reference:v1::2": "invalid image reference",
	} {
		// PushImage has to refuse too, before it contacts Docker.
		if err := PushImage(PushOptions{ImageName: image}, false); err == nil || !strings.Contains(err.Error(), command) {
			t.Errorf("%s: got %v, want %q mentioned", image, err, command)
		}
	}
}

func TestPushImageToGCRRefusesOtherRegistries(t *testing.T) {
	for _, image := range []string{"app:v1", "ghcr.io/o/app:v1"} {
		if err := PushImageToGCR(PushOptions{ImageName: image}, false); err == nil || !strings.Contains(err.Error(), "not a Google registry") {
			t.Errorf("%s: got %v", image, err)
		}
	}
}

func TestPushImageToGCRTimeout(t *testing.T) {
	stop := make(chan struct{})
	daemon := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/push") {
			<-stop
		}
	}))
	defer daemon.Close()
	defer close(stop)
	t.Setenv("DOCKER_HOST", "tcp://"+daemon.Listener.Addr().String())

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.Mkdir(filepath.Join(home, ".docker"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `{"auths":{"gcr.io":{"auth":"` + base64.StdEncoding.EncodeToString([]byte("user:fake")) + `"}}}`
	if err := os.WriteFile(filepath.Join(home, ".docker", "config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- PushImageToGCR(PushOptions{ImageName: "gcr.io/p/app:v1", Timeout: 100 * time.Millisecond}, false)
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "deadline") {
			t.Errorf("got %v, want the timeout", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the push ignored its timeout")
	}
}

const ownRegistry = "123456789012.dkr.ecr.us-east-1.amazonaws.com"

// fakeECR answers for the account 123456789012, which has no repositories.
type fakeECR struct {
	created string
	sizes   []int // of the batches to delete
}

func (f *fakeECR) client(t *testing.T) *ecr.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			RepositoryName string `json:"repositoryName"`
			ImageIDs       []struct {
				ImageDigest string `json:"imageDigest"`
			} `json:"imageIds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		_, operation, _ := strings.Cut(r.Header.Get("X-Amz-Target"), ".")
		switch operation {
		case "GetAuthorizationToken":
			_, _ = fmt.Fprintf(w, `{"authorizationData":[{"authorizationToken":%q,"proxyEndpoint":"https://%s"}]}`,
				base64.StdEncoding.EncodeToString([]byte("AWS:fake")), ownRegistry)
		case "DescribeRepositories":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"__type":"RepositoryNotFoundException","message":"none"}`))
		case "CreateRepository":
			f.created = in.RepositoryName
			_, _ = w.Write([]byte(`{}`))
		case "BatchDeleteImage":
			f.sizes = append(f.sizes, len(in.ImageIDs))
			_, _ = fmt.Fprintf(w, `{"failures":[{"imageId":{"imageDigest":%q},"failureCode":"ImageNotFound"},{"imageId":{"imageDigest":%q},"failureCode":"KmsError","failureReason":"no key"}]}`,
				in.ImageIDs[0].ImageDigest, in.ImageIDs[1].ImageDigest)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("AWS_ACCESS_KEY_ID", "fake")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "fake")
	t.Setenv("AWS_ENDPOINT_URL_ECR", server.URL)
	api, err := newECRClient(context.Background(), "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func TestPushToECR(t *testing.T) {
	var pushed string
	daemon := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if path, ok := strings.CutSuffix(r.URL.Path, "/push"); ok {
			_, name, _ := strings.Cut(path, "/images/")
			pushed = name + ":" + r.URL.Query().Get("tag")
		}
	}))
	defer daemon.Close()
	t.Setenv("DOCKER_HOST", "tcp://"+daemon.Listener.Addr().String())

	fake := &fakeECR{}
	api := fake.client(t)
	err := pushToECR(context.Background(), NewECRLogger(), api, "999999999999.dkr.ecr.us-east-1.amazonaws.com/app:v1", "app")
	if err == nil || !strings.Contains(err.Error(), "999999999999") || !strings.Contains(err.Error(), ownRegistry) {
		t.Errorf("got %v, want both registries named", err)
	}
	if fake.created != "" || pushed != "" {
		t.Errorf("created %q and pushed %q in the wrong account", fake.created, pushed)
	}

	image := ownRegistry + "/team/app:v1"
	if err := pushToECR(context.Background(), NewECRLogger(), api, image, "team/app"); err != nil {
		t.Fatal(err)
	}
	if fake.created != "team/app" || pushed != image {
		t.Errorf("created %q and pushed %q, want team/app and %s", fake.created, pushed, image)
	}
}

func TestECRRemover(t *testing.T) {
	digests := make([]string, 150)
	for i := range digests {
		digests[i] = fmt.Sprintf("sha256:%d", i)
	}
	fake := &fakeECR{}
	_, err := ecrRemover(fake.client(t), "app")(context.Background(), digests)
	if !reflect.DeepEqual(fake.sizes, []int{100, 50}) {
		t.Errorf("batches %v", fake.sizes)
	}
	if err == nil || !strings.Contains(err.Error(), "sha256:1: KmsError: no key") || strings.Contains(err.Error(), "ImageNotFound") {
		t.Errorf("got %v", err)
	}
}

func TestECRLogin(t *testing.T) {
	(&fakeECR{}).client(t)
	if _, login, err := ecrLogin(context.Background(), ownRegistry); err != nil || login.Password != "fake" {
		t.Errorf("got %q, %v", login.Password, err)
	}
	if _, _, err := ecrLogin(context.Background(), "999999999999.dkr.ecr.us-east-1.amazonaws.com"); err == nil || !strings.Contains(err.Error(), ownRegistry) {
		t.Errorf("another account: %v", err)
	}
}
