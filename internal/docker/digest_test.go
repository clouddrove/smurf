package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	stream := `{"status":"Pushed","id":"layer1"}` + "\n" + `{"status":"v1: digest: ` + digest + ` size: 528"}`

	for ref, repo := range map[string]string{
		"localhost:5000/app:v1": "localhost:5000/app",
		"localhost:5000/app":    "localhost:5000/app",
		"ghcr.io/org/app:v1":    "ghcr.io/org/app",
	} {
		out := filepath.Join(t.TempDir(), "output")
		t.Setenv("SMURF_OUTPUT_FILE", out)
		publishDigest(ref, []byte(stream))
		got, err := os.ReadFile(out) // #nosec G304 -- path from t.TempDir
		if err != nil {
			t.Fatal(err)
		}
		if want := "digest=" + digest + "\nimage=" + repo + "@" + digest + "\n"; string(got) != want {
			t.Errorf("%s: got %q, want %q", ref, got, want)
		}
		if got := PushedDigest(ref); got != digest {
			t.Errorf("PushedDigest(%s) = %q", ref, got)
		}
	}
}

func TestSeveritiesFrom(t *testing.T) {
	got, err := severitiesFrom("high")
	if err != nil || got != "CRITICAL,HIGH" {
		t.Errorf("severitiesFrom(high) = %q, %v", got, err)
	}
	if _, err := severitiesFrom("hihg"); err == nil {
		t.Error("a misspelled severity must fail, or the gate would never close")
	}
}
