package docker

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// contextEntries builds the context for a directory and returns name to symlink
// target, with an empty target for anything that is not a symlink.
func contextEntries(t *testing.T, dir, dockerfile string) map[string]string {
	t.Helper()
	patterns, err := readDockerignore(dir, filepath.Join(dir, dockerfile))
	if err != nil {
		t.Fatal(err)
	}
	rc, _, err := createTarball(dir, patterns)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = rc.Close()
		_ = os.Remove(rc.Name())
	}()

	entries := map[string]string{}
	for tr := tar.NewReader(rc); ; {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return entries
		}
		if err != nil {
			t.Fatal(err)
		}
		entries[hdr.Name] = hdr.Linkname
	}
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// An ignored .env used to be sent to the daemon, so COPY . . put it in the image.
func TestBuildContext_HonoursDockerignore(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".dockerignore":  "# comment\n.env\n**/*.key\nlogs\n!logs/keep.txt\nDockerfile\n",
		".env":           "SECRET=1",
		"Dockerfile":     "FROM scratch",
		"app/main.go":    "package main",
		"app/server.key": "key",
		"logs/a.log":     "a",
		"logs/keep.txt":  "keep",
	})
	got := contextEntries(t, dir, "Dockerfile")

	for _, name := range []string{".env", "app/server.key", "logs/a.log"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s is ignored but was sent to the daemon", name)
		}
	}
	// The daemon needs the Dockerfile even when the ignore file lists it.
	for _, name := range []string{"Dockerfile", ".dockerignore", "app/main.go", "logs/keep.txt"} {
		if _, ok := got[name]; !ok {
			t.Errorf("%s is missing from the context", name)
		}
	}
}

func TestBuildContext_DockerfileSpecificIgnoreWins(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".dockerignore":                 "a.txt\n",
		"build/Dockerfile.dockerignore": "b.txt\n",
		"build/Dockerfile":              "FROM scratch",
		"a.txt":                         "a",
		"b.txt":                         "b",
	})
	got := contextEntries(t, dir, "build/Dockerfile")

	if _, ok := got["a.txt"]; !ok {
		t.Error("a.txt should be sent: the Dockerfile's own ignore file replaces the root one")
	}
	if _, ok := got["b.txt"]; ok {
		t.Error("b.txt should be ignored")
	}
}

func TestBuildContext_NoIgnoreFileSendsEverything(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"Dockerfile": "FROM scratch", "a.txt": "a"})
	if err := os.Symlink("a.txt", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	got := contextEntries(t, dir, "Dockerfile")

	if len(got) != 3 {
		t.Errorf("entries = %v, want all three", got)
	}
	if got["link"] != "a.txt" {
		t.Errorf("symlink points at %q, want a.txt", got["link"])
	}
}

func TestCheckPlatform(t *testing.T) {
	for platform, valid := range map[string]bool{
		"": true, "linux/amd64": true, "linux/arm/v7": true,
		"linux": false, "linux/": false, "linux/arm/v7/x": false,
	} {
		if err := checkPlatform(platform); (err == nil) != valid {
			t.Errorf("checkPlatform(%q) = %v", platform, err)
		}
	}
}
