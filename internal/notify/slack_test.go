package notify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSlack(t *testing.T) {
	for _, name := range []string{"CI_JOB_URL", "CIRCLE_BUILD_URL", "BUILD_URL"} {
		t.Setenv(name, "")
	}
	t.Setenv("GITHUB_RUN_ID", "7")
	t.Setenv("GITHUB_SERVER_URL", "https://github.test")
	t.Setenv("GITHUB_REPOSITORY", "acme/shop")
	status := http.StatusOK
	var text string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		text = body.Text
		w.WriteHeader(status)
	}))
	t.Setenv(WebhookVar, server.URL+"/services/hidden-part")

	if err := Slack(t.Context(), "deploy failed", "<!channel> password=hunter2secret "+strings.Repeat("é", 600)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"*deploy failed*", "&lt;!channel&gt;", "...", "<https://github.test/acme/shop/actions/runs/7|"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in %s", want, text)
		}
	}
	if strings.Contains(text, "hunter2secret") {
		t.Errorf("a secret was sent: %s", text)
	}

	status = http.StatusNotFound
	if err := Slack(t.Context(), "x", ""); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a refused message: %v", err)
	}
	server.Close()
	bad := []string{server.URL + "/services/hidden-part", "http://hooks.test/services/hidden-part", "://hidden-part"}
	for _, address := range bad {
		t.Setenv(WebhookVar, address)
		if err := Slack(t.Context(), "x", ""); err == nil || strings.Contains(err.Error(), "hidden-part") {
			t.Errorf("%s: %v", address, err)
		}
	}
}
