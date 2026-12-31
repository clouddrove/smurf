package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
)

// fakeRegistry answers like a registry that holds the given manifests.
type fakeRegistry struct {
	tags    map[string]string // tag to digest
	content map[string]string // digest to body
	types   map[string]string
	deleted []string
}

func (f *fakeRegistry) put(mediaType, body string) string {
	d := digest.FromString(body).String()
	f.content[d], f.types[d] = body, mediaType
	return d
}

// image stores an image built the given number of days ago. Zero has no date.
func (f *fakeRegistry) image(name string, days int) string {
	const manifest, config = "application/vnd.oci.image.manifest.v1+json", "application/vnd.oci.image.config.v1+json"
	when := "1970-01-01T00:00:00Z"
	if days > 0 {
		when = time.Now().AddDate(0, 0, -days).Format(time.RFC3339)
	}
	body := fmt.Sprintf(`{"created":%q,"name":%q}`, when, name)
	d := f.put(config, body)
	return f.put(manifest, fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":%q,"digest":%q,"size":%d},"layers":[]}`, manifest, config, d, len(body)))
}

func (f *fakeRegistry) index(name string, children ...string) string {
	const index = "application/vnd.oci.image.index.v1+json"
	var list []string
	for _, c := range children {
		list = append(list, fmt.Sprintf(`{"mediaType":%q,"digest":%q,"size":%d}`, f.types[c], c, len(f.content[c])))
	}
	return f.put(index, fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[%s],"annotations":{"n":%q}}`, index, strings.Join(list, ","), name))
}

func (f *fakeRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := path.Base(r.URL.Path)
	if strings.HasSuffix(r.URL.Path, "/tags/list") {
		tags := []string{}
		for t := range f.tags {
			tags = append(tags, t)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "app", "tags": tags})
		return
	}
	if d, ok := f.tags[name]; ok {
		name = d
	}
	body, ok := f.content[name]
	if !ok || slices.Contains(f.deleted, name) {
		http.Error(w, `{"errors":[{"code":"MANIFEST_UNKNOWN"}]}`, http.StatusNotFound)
		return
	}
	if r.Method == http.MethodDelete {
		f.deleted = append(f.deleted, name)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", f.types[name])
	w.Header().Set("Docker-Content-Digest", name)
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

func TestCleanup(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	f := &fakeRegistry{tags: map[string]string{}, content: map[string]string{}, types: map[string]string{}}
	server := httptest.NewServer(f)
	defer server.Close()
	repository := strings.TrimPrefix(server.URL, "http://") + "/team/app"

	shared, amd, arm := f.image("shared", 50), f.image("amd", 60), f.image("arm", 60)
	orphan := f.image("orphan", 70)
	orphanIndex := f.index("orphan", orphan) // runs, but no tag points to it any more
	f.tags = map[string]string{
		"new": f.image("new", 1), "newer": f.image("newer", 0), "second": f.image("second", 2),
		"young": f.image("young", 5), "old": f.image("old", 40), "v1.0": f.image("release", 90),
		"running": f.image("running", 80), "cron": f.image("cron", 81), "digest": f.image("digest", 82),
		"multi": f.index("multi", amd, arm), "kept": f.index("kept", shared), "multi-shared": f.index("multi-shared", shared),
		"kept-amd64": shared, "orphan-amd64": orphan,
		"cache": f.put("application/vnd.oci.image.manifest.v1+json", `{"schemaVersion":2,"config":{"mediaType":"application/vnd.buildkit.cacheconfig.v0"}}`),
	}
	f.tags["also-old"] = f.tags["old"]
	f.tags["sha256-"+strings.Repeat("a", 64)+".sig"] = f.image("signature", 99)

	opts := CleanupOptions{
		Repository: repository, Keep: 2, OlderThan: 30 * 24 * time.Hour, KeepTags: []string{"v*", "kept"},
		InUse: []string{repository + ":running", repository + ":cron@" + f.tags["cron"], "docker-pullable://" + repository + "@" + f.tags["digest"], repository + "@" + orphanIndex, "other/app:old", "sha256:garbage", ""},
	}
	report, err := Cleanup(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.deleted) != 0 || report.Deleted {
		t.Fatal("deleted something without being asked to")
	}
	var remove []string
	for _, img := range report.Remove {
		slices.Sort(img.Tags)
		remove = append(remove, strings.Join(img.Tags, "+"))
	}
	slices.Sort(remove)
	if want := []string{"also-old+old", "multi", "multi-shared"}; !reflect.DeepEqual(remove, want) {
		t.Errorf("would remove %v, want %v", remove, want)
	}

	opts.Delete = true
	if report, err = Cleanup(context.Background(), opts); err != nil || !report.Deleted {
		t.Fatalf("%+v, %v", report, err)
	}
	want := []string{f.tags["old"], f.tags["multi"], amd, arm, f.tags["multi-shared"]}
	slices.Sort(want)
	got := slices.Clone(f.deleted)
	slices.Sort(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
	if slices.Index(f.deleted, f.tags["multi"]) > slices.Index(f.deleted, amd) {
		t.Error("deleted a platform before the image that refers to it")
	}
	if report, err = Cleanup(context.Background(), opts); err != nil || len(report.Remove) != 0 {
		t.Errorf("a second run found %+v, %v", report.Remove, err)
	}
}

// The platforms of an image that stays have to stay too, or it cannot be pulled.
func TestKeepRefused(t *testing.T) {
	r := &CleanupReport{Remove: []CleanupImage{
		{Digest: "stays", children: []string{"amd", "shared"}},
		{Digest: "goes", children: []string{"arm", "shared"}},
	}}
	r.keepRefused(map[string]string{"stays": "why"})
	if len(r.Keep) != 1 || r.Keep[0].Reason != "why" || len(r.Remove) != 1 || r.Remove[0].Digest != "goes" {
		t.Fatalf("%+v", r)
	}
	if got, want := r.digestsToRemove(map[string]bool{}), [][]string{{"goes"}, {"arm"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCleanup_Rejects(t *testing.T) {
	for name, tc := range map[string]struct {
		opts CleanupOptions
		want string
	}{
		"tag":         {CleanupOptions{Repository: "ghcr.io/a/b:v1", Keep: 1}, "leave out the tag"},
		"Docker Hub":  {CleanupOptions{Repository: "acme/api", Keep: 1}, "Docker Hub"},
		"Google":      {CleanupOptions{Repository: "eu-docker.pkg.dev/p/r/api", Keep: 1}, "Artifact Registry"},
		"everything":  {CleanupOptions{Repository: "ghcr.io/a/b"}, "every image"},
		"negative":    {CleanupOptions{Repository: "ghcr.io/a/b", Keep: -1}, "negative"},
		"bad pattern": {CleanupOptions{Repository: "ghcr.io/a/b", Keep: 1, KeepTags: []string{"["}}, "--keep-tag"},
	} {
		if _, err := Cleanup(context.Background(), tc.opts); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestGHCRRemover(t *testing.T) {
	var deleted []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "/users/me/packages/container/team%2Fapp/versions"
		switch p := r.URL.EscapedPath(); {
		case r.Header.Get("Authorization") != "Bearer secret":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodGet && p == base:
			var list []map[string]any
			if r.URL.Query().Get("page") == "1" {
				for i := range 100 {
					list = append(list, map[string]any{"id": i, "name": fmt.Sprintf("sha256:%d", i)})
				}
			} else {
				list = append(list, map[string]any{"id": 100, "name": "sha256:100"})
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodDelete && p == base+"/7":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"not yours"}`))
		case r.Method == http.MethodDelete && p == base+"/8":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"Publicly visible package versions with more than 5000 downloads cannot be deleted."}`))
		case r.Method == http.MethodDelete:
			deleted = append(deleted, path.Base(p))
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	refused, err := ghcrRemover(server.URL, "secret", "me/team/app")(context.Background(), []string{"sha256:7", "sha256:8", "sha256:100", "sha256:gone"})
	if err == nil || !strings.Contains(err.Error(), "sha256:7: ") || strings.Contains(err.Error(), "sha256:8") || len(refused) != 1 || refused["sha256:8"] == "" || !reflect.DeepEqual(deleted, []string{"100"}) {
		t.Errorf("deleted %v, refused %v, err %v", deleted, refused, err)
	}
	if _, err := ghcrRemover(server.URL, "wrong", "me/app")(context.Background(), nil); err == nil {
		t.Error("a refused login was not reported")
	}
}
