package ci

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeComments keeps comments like GitHub and GitLab do. With actions, the token
// belongs to no user, as in GitHub Actions.
func fakeComments(t *testing.T, comments *[]map[string]any, actions bool) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, _ *http.Request) {
		if actions {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = fmt.Fprint(w, `{"id": 7}`)
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(*comments)
	})
	mux.HandleFunc("POST /", func(w http.ResponseWriter, r *http.Request) {
		c := map[string]any{"id": len(*comments) + 1, "user": map[string]any{"id": 7, "type": "Bot"}}
		_ = json.NewDecoder(r.Body).Decode(&c)
		*comments = append(*comments, c)
		w.WriteHeader(http.StatusCreated)
	})
	edit := func(_ http.ResponseWriter, r *http.Request) { // the ID is the last part of the path
		id, _ := strconv.Atoi(path.Base(r.URL.Path))
		_ = json.NewDecoder(r.Body).Decode(&(*comments)[id-1])
	}
	mux.HandleFunc("PATCH /", edit)
	mux.HandleFunc("PUT /", edit)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t" && r.Header.Get("PRIVATE-TOKEN") != "t" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestComment_GitHub(t *testing.T) {
	var comments []map[string]any
	event := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(event, []byte(`{"pull_request": {"number": 5, "head": {"sha": "abcdef123456"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_EVENT_PATH", event)
	t.Setenv("GITHUB_REPOSITORY", "o/r")
	t.Setenv("GITHUB_API_URL", fakeComments(t, &comments, true))
	t.Setenv("GITHUB_TOKEN", "t")
	checkComments(t, &comments)
}

func TestComment_GitLab(t *testing.T) {
	var comments []map[string]any
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITLAB_CI", "true")
	t.Setenv("CI_MERGE_REQUEST_IID", "5")
	t.Setenv("CI_PROJECT_ID", "1")
	t.Setenv("CI_API_V4_URL", fakeComments(t, &comments, false))
	t.Setenv("CI_COMMIT_SHA", "abcdef123456")
	t.Setenv("GITLAB_TOKEN", "t")
	checkComments(t, &comments)
}

func checkComments(t *testing.T, comments *[]map[string]any) {
	t.Helper()
	t.Setenv("SMURF_SUMMARY_FILE", "")
	t.Setenv("GITHUB_STEP_SUMMARY", "")
	t.Cleanup(func() { CommentAs("") })

	Summary("not asked for")
	if len(*comments) != 0 {
		t.Fatal("a comment was written without CommentAs")
	}
	CommentAs("plan a")
	if !SummaryEnabled() {
		t.Error("the summary is not built for the comment")
	}
	Summary("first")
	Summary("second")
	CommentAs("plan b")
	Summary("other")
	if len(*comments) != 2 {
		t.Fatalf("got %d comments, want one per key", len(*comments))
	}
	if body := (*comments)[0]["body"].(string); !strings.Contains(body, "second") || strings.Contains(body, "first") || !strings.Contains(body, "Commit abcdef1") {
		t.Errorf("the comment was not replaced: %s", body)
	}

	// Somebody else copied the marker.
	(*comments)[1]["user"] = map[string]any{"id": 8, "type": "User"}
	Summary("again")
	if len(*comments) != 3 || strings.Contains((*comments)[1]["body"].(string), "again") {
		t.Error("the comment of another user was changed")
	}
}

func TestCommentAPI_NeedsPullRequest(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITLAB_CI", "true")
	t.Setenv("CI_MERGE_REQUEST_IID", "")
	if _, err := newCommentAPI(); err != errNoPullRequest {
		t.Errorf("got %v", err)
	}
	t.Setenv("CI_MERGE_REQUEST_IID", "5")
	t.Setenv("GITLAB_TOKEN", "")
	if _, err := newCommentAPI(); err == nil || !strings.Contains(err.Error(), "GITLAB_TOKEN") {
		t.Errorf("got %v", err)
	}
}
