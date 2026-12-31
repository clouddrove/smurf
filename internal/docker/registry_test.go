package docker

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go/aws"         //nolint:staticcheck // the SDK that pushEcr.go uses
	"github.com/aws/aws-sdk-go/aws/awserr"  //nolint:staticcheck // the SDK that pushEcr.go uses
	"github.com/aws/aws-sdk-go/aws/request" //nolint:staticcheck // the SDK that pushEcr.go uses
	"github.com/aws/aws-sdk-go/service/ecr" //nolint:staticcheck // the SDK that pushEcr.go uses
	"github.com/aws/aws-sdk-go/service/ecr/ecriface"
)

func TestCheckHubImage(t *testing.T) {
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
	ecriface.ECRAPI
	created string
}

func (f *fakeECR) GetAuthorizationTokenWithContext(aws.Context, *ecr.GetAuthorizationTokenInput, ...request.Option) (*ecr.GetAuthorizationTokenOutput, error) {
	return &ecr.GetAuthorizationTokenOutput{AuthorizationData: []*ecr.AuthorizationData{{
		AuthorizationToken: aws.String(base64.StdEncoding.EncodeToString([]byte("AWS:fake"))),
		ProxyEndpoint:      aws.String("https://" + ownRegistry),
	}}}, nil
}

func (f *fakeECR) DescribeRepositoriesWithContext(aws.Context, *ecr.DescribeRepositoriesInput, ...request.Option) (*ecr.DescribeRepositoriesOutput, error) {
	return nil, awserr.New(ecr.ErrCodeRepositoryNotFoundException, "none", nil)
}

func (f *fakeECR) CreateRepositoryWithContext(_ aws.Context, in *ecr.CreateRepositoryInput, _ ...request.Option) (*ecr.CreateRepositoryOutput, error) {
	f.created = aws.StringValue(in.RepositoryName)
	return &ecr.CreateRepositoryOutput{}, nil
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
	err := pushToECR(context.Background(), NewECRLogger(), fake, "999999999999.dkr.ecr.us-east-1.amazonaws.com/app:v1", "app")
	if err == nil || !strings.Contains(err.Error(), "999999999999") || !strings.Contains(err.Error(), ownRegistry) {
		t.Errorf("got %v, want both registries named", err)
	}
	if fake.created != "" || pushed != "" {
		t.Errorf("created %q and pushed %q in the wrong account", fake.created, pushed)
	}

	image := ownRegistry + "/team/app:v1"
	if err := pushToECR(context.Background(), NewECRLogger(), fake, image, "team/app"); err != nil {
		t.Fatal(err)
	}
	if fake.created != "team/app" || pushed != image {
		t.Errorf("created %q and pushed %q, want team/app and %s", fake.created, pushed, image)
	}
}

type fakeECRDelete struct {
	ecriface.ECRAPI
	sizes []int
}

func (f *fakeECRDelete) BatchDeleteImageWithContext(_ aws.Context, in *ecr.BatchDeleteImageInput, _ ...request.Option) (*ecr.BatchDeleteImageOutput, error) {
	f.sizes = append(f.sizes, len(in.ImageIds))
	return &ecr.BatchDeleteImageOutput{Failures: []*ecr.ImageFailure{
		{ImageId: in.ImageIds[0], FailureCode: aws.String(ecr.ImageFailureCodeImageNotFound)},
		{ImageId: in.ImageIds[1], FailureCode: aws.String(ecr.ImageFailureCodeKmsError), FailureReason: aws.String("no key")},
	}}, nil
}

func TestECRRemover(t *testing.T) {
	digests := make([]string, 150)
	for i := range digests {
		digests[i] = fmt.Sprintf("sha256:%d", i)
	}
	api := &fakeECRDelete{}
	err := ecrRemover(api, "app")(context.Background(), digests)
	if !reflect.DeepEqual(api.sizes, []int{100, 50}) {
		t.Errorf("batches %v", api.sizes)
	}
	if err == nil || !strings.Contains(err.Error(), "sha256:1: KmsError: no key") || strings.Contains(err.Error(), "ImageNotFound") {
		t.Errorf("got %v", err)
	}
}
