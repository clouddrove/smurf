// Package notify tells people about a run.
package notify

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/redact"
)

// WebhookVar holds the address of a Slack incoming webhook, which is a secret.
const WebhookVar = "SMURF_SLACK_WEBHOOK"

const maxDetail = 500

// Enabled reports whether there is somewhere to send a message.
func Enabled() bool { return os.Getenv(WebhookVar) != "" }

// Always reports whether successful changes are announced too.
func Always() bool { return os.Getenv("SMURF_SLACK_ON") == "always" }

// Slack sends a message with a title, an optional detail such as an error, and a
// link to the CI job.
func Slack(ctx context.Context, title, detail string) error {
	address, err := url.Parse(os.Getenv(WebhookVar))
	if err != nil || address.Scheme != "https" && address.Hostname() != "127.0.0.1" {
		return errors.New(WebhookVar + " is not an https address") // without it, as it is a secret
	}
	body, err := json.Marshal(map[string]string{"text": message(title, detail)})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address.String(), bytes.NewReader(body)) // #nosec G704 -- the webhook of the user
	if err != nil {
		return errors.New("cannot use the address in " + WebhookVar)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req) // #nosec G704 -- as above
	if err != nil {
		var withAddress *url.Error
		if errors.As(err, &withAddress) {
			err = withAddress.Err
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("Slack answered %s", resp.Status)
	}
	return nil
}

// Slack reads these three characters as markup, such as <!channel>.
var escape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func message(title, detail string) string {
	text := "*" + escape.Replace(title) + "*"
	if detail = strings.TrimSpace(redact.Secrets(detail)); detail != "" {
		if runes := []rune(detail); len(runes) > maxDetail {
			detail = string(runes[:maxDetail]) + "..."
		}
		text += "\n```" + escape.Replace(strings.ReplaceAll(detail, "```", "'''")) + "```"
	}
	if link := jobURL(); link != "" {
		text += "\n<" + link + "|Open the job>"
	}
	return text
}

// jobURL returns the page of the CI job: GitHub, GitLab, CircleCI or Jenkins.
func jobURL() string {
	if id := os.Getenv("GITHUB_RUN_ID"); id != "" {
		return os.Getenv("GITHUB_SERVER_URL") + "/" + os.Getenv("GITHUB_REPOSITORY") + "/actions/runs/" + id
	}
	return cmp.Or(os.Getenv("CI_JOB_URL"), os.Getenv("CIRCLE_BUILD_URL"), os.Getenv("BUILD_URL"))
}
