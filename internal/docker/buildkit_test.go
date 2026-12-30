package docker

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestCacheRef(t *testing.T) {
	for _, tc := range []struct{ cache, image, want, err string }{
		{"ghcr.io/acme/app", "ghcr.io/acme/app:v1", "ghcr.io/acme/app:buildcache", ""},
		{"localhost:5055/app:cache", "app:v1", "localhost:5055/app:cache", ""},
		{"ghcr.io/acme/app:v1", "ghcr.io/acme/app:v1", "", "overwrite"},
		{"123.dkr.ecr.us-east-1.amazonaws.com/app:v1", "app:v1", "", "overwrite"},
		{"acme/app:v1", "acme/app:v1", "", "overwrite"},
		{"type=registry,ref=x", "app:v1", "", "invalid cache reference"},
	} {
		got, err := cacheRef(tc.cache, tc.image)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("cacheRef(%q, %q) error = %v, want %q", tc.cache, tc.image, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("cacheRef(%q, %q) = %q, %v, want %q", tc.cache, tc.image, got, err, tc.want)
		}
	}
}

func TestBuildxArgs(t *testing.T) {
	opts := BuildOptions{ContextDir: "ctx", DockerfilePath: "ctx/sub/Dockerfile", BuildArgs: map[string]string{"B": "2", "A": "1=1"}}
	got := strings.Join(buildxArgs("app:v1", "r/app:buildcache", "smurf", opts), " ")
	for _, want := range []string{
		"--file ctx/sub/Dockerfile", "--builder smurf", "--pull",
		"--cache-from type=registry,ref=r/app:buildcache", "mode=max", "ignore-error=true",
		"--build-arg A=1=1 --build-arg B=2 ctx",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}

	opts.BuildKit = true
	plain := buildxArgs("app:v1", "", "", opts)
	for _, unwanted := range []string{"--pull", "--cache-from", "--cache-to", "--builder", "--no-cache"} {
		if slices.Contains(plain, unwanted) {
			t.Errorf("unexpected %s in %v", unwanted, plain)
		}
	}
}

func TestClassicBuilderRejectsCache(t *testing.T) {
	if _, err := useBuildKit(context.Background(), BuildOptions{Classic: true, Cache: "r/app"}); err == nil {
		t.Error("a registry cache with the classic builder must be an error")
	}
	if kit, err := useBuildKit(context.Background(), BuildOptions{Classic: true}); kit || err != nil {
		t.Errorf("got %v, %v, want the classic builder", kit, err)
	}
}

func TestPrintBuildOutput(t *testing.T) {
	got := printBuildOutput(strings.NewReader("#5 [2/3] RUN echo CACHED\n#5 CACHED\n#6 ERROR: exit code: 3\n#7 CACHED\nERROR: failed to build: failed to solve"))
	if want := (buildOutput{cached: 2, reason: "failed to solve"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	// The first build finds no cache to import, which is not worth a warning.
	got = printBuildOutput(strings.NewReader("#4 importing cache manifest from r/app\n#4 ERROR: not found\n#14 exporting cache to registry\n#14 DONE 1s\n"))
	if got.cacheFailed {
		t.Error("a missing cache was reported as a failed export")
	}
	got = printBuildOutput(strings.NewReader("#14 exporting cache to registry\n#14 ERROR: denied\n"))
	if !got.cacheFailed {
		t.Error("a failed cache export was not noticed")
	}
}

func TestBuilderDriver(t *testing.T) {
	if got := builderDriver("Name:   default\nDriver: docker\n\nNodes:\n"); got != "docker" {
		t.Errorf("got %q", got)
	}
}
