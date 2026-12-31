package ci

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeComments keeps comments like GitHub and GitLab do. With actions, the token
// belongs to no user, as in GitHub Actions.
func fakeComments(t *testing.T, comments *[]map[string]any, actions bool) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t" && r.Header.Get("PRIVATE-TOKEN") != "t" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodGet:
			if strings.HasSuffix(r.URL.Path, "/user") {
				if actions {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				_, _ = fmt.Fprint(w, `{"id": 7}`)
				return
			}
			_ = json.NewEncoder(w).Encode(*comments)
		case http.MethodPost:
			c := map[string]any{"id": len(*comments) + 1}
			c["user"] = map[string]any{"id": 7, "type": "Bot"}
			_ = json.NewDecoder(r.Body).Decode(&c)
			*comments = append(*comments, c)
			w.WriteHeader(http.StatusCreated)
		default: // the ID is the last part of the path
			for _, c := range *comments {
				if strings.HasSuffix(r.URL.Path, fmt.Sprintf("/%v", c["id"])) {
					_ = json.NewDecoder(r.Body).Decode(&c)
				}
			}
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestComment(t *testing.T) {
	for _, system := range []string{"github", "gitlab"} {
		t.Run(system, func(t *testing.T) {
			for _, name := range []string{"GITHUB_ACTIONS", "GITLAB_CI", "SMURF_SUMMARY_FILE", "GITHUB_STEP_SUMMARY"} {
				t.Setenv(name, "")
			}
			t.Cleanup(func() { CommentAs("") })
			var comments []map[string]any
			api := fakeComments(t, &comments, system == "github")
			if system == "github" {
				event := filepath.Join(t.TempDir(), "event.json")
				if err := os.WriteFile(event, []byte(`{"pull_request": {"number": 5, "head": {"sha": "abcdef123456"}}}`), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("GITHUB_ACTIONS", "true")
				t.Setenv("GITHUB_EVENT_PATH", event)
				t.Setenv("GITHUB_REPOSITORY", "o/r")
				t.Setenv("GITHUB_API_URL", api)
				t.Setenv("GITHUB_TOKEN", "t")
			} else {
				t.Setenv("GITLAB_CI", "true")
				t.Setenv("CI_MERGE_REQUEST_IID", "5")
				t.Setenv("CI_PROJECT_ID", "1")
				t.Setenv("CI_API_V4_URL", api)
				t.Setenv("CI_COMMIT_SHA", "abcdef123456")
				t.Setenv("GITLAB_TOKEN", "t")
			}

			Summary("not asked for")
			if len(comments) != 0 {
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
			if len(comments) != 2 {
				t.Fatalf("got %d comments, want one per key", len(comments))
			}
			if body := comments[0]["body"].(string); !strings.Contains(body, "second") || strings.Contains(body, "first") || !strings.Contains(body, "Commit abcdef1") {
				t.Errorf("the comment was not replaced: %s", body)
			}

			// Somebody else copied the marker.
			comments[1]["user"] = map[string]any{"id": 8, "type": "User"}
			Summary("again")
			if len(comments) != 3 || strings.Contains(comments[1]["body"].(string), "again") {
				t.Error("the comment of another user was changed")
			}
		})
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
