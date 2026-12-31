package ci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/redact"
)

// commentKey is set by CommentAs.
var commentKey string

// CommentAs makes Summary also write to the pull or merge request that the
// pipeline runs for. A later run with the same key replaces the comment, so key
// has to name what the summary is about.
func CommentAs(key string) { commentKey = key }

// commentAPI is where the comments of one pull or merge request are.
type commentAPI struct {
	list, edit, user string // URLs, edit without the ID
	editMethod       string
	header, token    string
	commit           string
	client           *http.Client
}

// comment is one of GitHub or GitLab. They call the owner user and author.
type comment struct {
	ID           int64
	Body         string
	User, Author struct {
		ID   int64
		Type string
	}
}

var errNoPullRequest = errors.New("this pipeline does not run for a pull or merge request")

// newCommentAPI reads what the CI system says about the pull request.
func newCommentAPI() (*commentAPI, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	switch {
	case IsGitHubActions():
		var event struct {
			PullRequest struct {
				Number int
				Head   struct{ SHA string }
			} `json:"pull_request"`
		}
		data, err := os.ReadFile(os.Getenv("GITHUB_EVENT_PATH")) // #nosec G304 G703 -- written by the runner
		if err != nil {
			return nil, fmt.Errorf("failed to read the event of this run: %w", err)
		}
		if err := json.Unmarshal(data, &event); err != nil {
			return nil, fmt.Errorf("failed to read the event of this run: %w", err)
		}
		if event.PullRequest.Number == 0 {
			return nil, errNoPullRequest
		}
		token := os.Getenv("GITHUB_TOKEN")
		if token == "" {
			return nil, errors.New("set GITHUB_TOKEN to ${{ github.token }}, and give the job the permission pull-requests: write")
		}
		api := os.Getenv("GITHUB_API_URL")
		issues := api + "/repos/" + os.Getenv("GITHUB_REPOSITORY") + "/issues"
		return &commentAPI{
			list: fmt.Sprintf("%s/%d/comments", issues, event.PullRequest.Number), edit: issues + "/comments",
			user: api + "/user", editMethod: http.MethodPatch, header: "Authorization", token: "Bearer " + token,
			commit: event.PullRequest.Head.SHA, client: client,
		}, nil
	case os.Getenv("GITLAB_CI") != "":
		iid := os.Getenv("CI_MERGE_REQUEST_IID")
		if iid == "" {
			return nil, errNoPullRequest
		}
		token := os.Getenv("GITLAB_TOKEN")
		if token == "" {
			return nil, errors.New("set GITLAB_TOKEN to an access token with the scope api, because the job token of GitLab cannot write comments")
		}
		api := os.Getenv("CI_API_V4_URL")
		notes := api + "/projects/" + url.PathEscape(os.Getenv("CI_PROJECT_ID")) + "/merge_requests/" + url.PathEscape(iid) + "/notes"
		return &commentAPI{
			list: notes, edit: notes, user: api + "/user", editMethod: http.MethodPut,
			header: "PRIVATE-TOKEN", token: token, commit: os.Getenv("CI_COMMIT_SHA"), client: client,
		}, nil
	}
	return nil, errors.New("comments work in GitHub Actions and GitLab CI. Elsewhere, use SMURF_SUMMARY_FILE")
}

// publishComment writes the comment. A plan that worked does not fail because of
// its comment, as pipelines of forks may only read. It says so instead.
func publishComment(markdown string) {
	api, err := newCommentAPI()
	if err == nil {
		err = api.put(context.Background(), commentKey, markdown)
	}
	switch {
	case errors.Is(err, errNoPullRequest):
		_, _ = fmt.Fprintf(os.Stderr, "No comment: %v.\n", err)
	case err != nil:
		message := redact.Secrets(err.Error())
		_, _ = fmt.Fprintf(os.Stderr, "Warning: the comment was not written: %s\n", message)
		Annotate(LevelWarning, "Comment not written", message)
	}
}

// put updates the comment that an earlier run wrote for key, or adds one.
func (a *commentAPI) put(ctx context.Context, key, markdown string) error {
	const maxBody = 60000 // GitHub accepts 65536 characters
	if len(markdown) > maxBody {
		markdown = strings.ToValidUTF8(markdown[:maxBody], "") + "\n\nThe rest is in the log.\n"
	}
	marker := fmt.Sprintf("<!-- smurf %x -->", sha256.Sum256([]byte(key)))
	body := marker + "\n" + markdown
	if len(a.commit) >= 7 {
		body += "\n<sub>Commit " + a.commit[:7] + "</sub>\n"
	}

	id, err := a.find(ctx, marker)
	if err != nil {
		return err
	}
	content := map[string]string{"body": body}
	if id == 0 {
		return a.call(ctx, http.MethodPost, a.list, content, nil)
	}
	return a.call(ctx, a.editMethod, fmt.Sprintf("%s/%d", a.edit, id), content, nil)
}

// find returns the ID of the comment with the marker, or 0. It has to be written
// by the owner of the token: anybody can copy the marker, and could edit the plan
// in their own comment after smurf wrote it there.
func (a *commentAPI) find(ctx context.Context, marker string) (int64, error) {
	const perPage = 100
	var me struct{ ID int64 }
	// The token of GitHub Actions has no user. Its comments are those of a bot.
	userErr := a.call(ctx, http.MethodGet, a.user, nil, &me)
	for page := 1; ; page++ {
		var comments []comment
		if err := a.call(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=%d&page=%d", a.list, perPage, page), nil, &comments); err != nil {
			return 0, err
		}
		for _, c := range comments {
			mine := c.User.ID+c.Author.ID == me.ID
			if userErr != nil {
				mine = c.User.Type == "Bot"
			}
			if mine && strings.HasPrefix(c.Body, marker) {
				return c.ID, nil
			}
		}
		if len(comments) < perPage {
			return 0, nil
		}
	}
}

func (a *commentAPI) call(ctx context.Context, method, address string, content, into any) error {
	var body io.Reader
	if content != nil {
		data, err := json.Marshal(content)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return err
	}
	req.Header.Set(a.header, a.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req) // #nosec G704 -- the API address that the CI system gives
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusMultipleChoices {
		hint := ""
		if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
			hint = ". The token may not write comments: GitHub needs the permission pull-requests: write, GitLab the scope api"
		}
		return fmt.Errorf("%s %s: %s%s", method, req.URL.Path, res.Status, hint)
	}
	if into == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(into)
}
