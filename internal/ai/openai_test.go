package ai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/fatih/color"
	"github.com/sashabaranov/go-openai"
)

// capture runs fn with stream, &os.Stdout or &os.Stderr, redirected to a pipe
// and returns what fn wrote.
func capture(t *testing.T, stream **os.File, fn func()) string {
	t.Helper()
	orig := *stream
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	*stream = w
	fn()
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	*stream = orig
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(out)
}

// disableColor forces plain-text output from the color package so assertions
// can match on content without ANSI escape sequences.
func disableColor(t *testing.T) {
	t.Helper()
	prev := color.NoColor
	color.NoColor = true
	t.Cleanup(func() { color.NoColor = prev })
}

func TestModelFromEnv(t *testing.T) {
	t.Run("falls back to default when unset", func(t *testing.T) {
		os.Unsetenv("OPENAI_MODEL")
		if got := modelFromEnv(); got != string(defaultModel) {
			t.Errorf("modelFromEnv() = %q, want default %q", got, defaultModel)
		}
		if defaultModel != openai.GPT4oMini {
			t.Errorf("defaultModel = %q, want %q", defaultModel, openai.GPT4oMini)
		}
	})

	t.Run("uses the override from the environment", func(t *testing.T) {
		t.Setenv("OPENAI_MODEL", "gpt-4-custom")
		if got := modelFromEnv(); got != "gpt-4-custom" {
			t.Errorf("modelFromEnv() = %q, want %q", got, "gpt-4-custom")
		}
	})

	t.Run("empty override falls back to default", func(t *testing.T) {
		t.Setenv("OPENAI_MODEL", "")
		if got := modelFromEnv(); got != string(defaultModel) {
			t.Errorf("modelFromEnv() = %q, want default %q", got, defaultModel)
		}
	})
}

func TestIsEnabled(t *testing.T) {
	t.Run("true when key is present", func(t *testing.T) {
		t.Setenv("OPENAI_API_KEY", "sk-test-key")
		if !IsEnabled() {
			t.Error("IsEnabled() = false, want true when OPENAI_API_KEY is set")
		}
	})

	t.Run("false and warns when key is missing", func(t *testing.T) {
		disableColor(t)
		t.Setenv("OPENAI_API_KEY", "")

		out := capture(t, &os.Stderr, func() {
			if IsEnabled() {
				t.Error("IsEnabled() = true, want false when OPENAI_API_KEY is empty")
			}
		})
		if !strings.Contains(out, "OPENAI_API_KEY") {
			t.Errorf("warning output = %q, want it to mention OPENAI_API_KEY", out)
		}
	})
}

func TestAskAI_NoAPIKey(t *testing.T) {
	// With no key and no endpoint, AskAI must return an error before any
	// network call is made. The assertion is on the contract rather than the
	// exact sentence: the message now also offers a way forward, and pinning
	// its wording would break every time that guidance improves.
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_BASE_URL", "")
	_, err := AskAI("anything")
	if err == nil {
		t.Fatal("AskAI expected an error when OPENAI_API_KEY is unset, got nil")
	}
	if !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Errorf("error = %q, want it to name the variable to set", err.Error())
	}
}

func TestAskAI_LocalEndpointNeedsNoKey(t *testing.T) {
	// A local server is the configuration that costs nothing, so an absent key
	// must not stop the call. Port 1 is chosen because nothing listens there:
	// the call is expected to fail on connection, which proves it got past the
	// credential check rather than being rejected before the network.
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:1/v1")
	t.Setenv(envNoCache, "1")

	_, err := AskAI("anything")

	if err == nil {
		t.Fatal("expected a connection failure, got nil")
	}
	if strings.Contains(err.Error(), "no OPENAI_API_KEY") {
		t.Errorf("a local endpoint must not be blocked on a missing key, got: %v", err)
	}
	if !strings.Contains(err.Error(), "127.0.0.1:1") {
		t.Errorf("the error should name the endpoint that failed, got: %v", err)
	}
}

func TestExplainError_NoAPIKey(t *testing.T) {
	// ExplainError redacts then calls AskAI; with no key it returns AskAI's error
	// without hitting the network.
	t.Setenv("OPENAI_API_KEY", "")
	out, err := ExplainError("some failure with ghp_1234567890abcdefABCDEF1234567890")
	if err == nil {
		t.Fatal("ExplainError expected an error when OPENAI_API_KEY is unset, got nil")
	}
	if out != "" {
		t.Errorf("ExplainError output = %q, want empty string on error", out)
	}
}

func TestAIExplainError(t *testing.T) {
	t.Run("no-op when useAI is false", func(t *testing.T) {
		out := capture(t, &os.Stderr, func() { AIExplainError(false, "boom") })
		if strings.Contains(out, "Smurf AI Analysis") {
			t.Errorf("output = %q, want no analysis when useAI is false", out)
		}
	})

	t.Run("no analysis printed when AI is not enabled", func(t *testing.T) {
		disableColor(t)
		t.Setenv("OPENAI_API_KEY", "")

		out := capture(t, &os.Stderr, func() { AIExplainError(true, "boom") })
		if strings.Contains(out, "Smurf AI Analysis") {
			t.Errorf("output = %q, want no analysis header when no API key is present", out)
		}
	})
}

// "stf output -o json --ai" printed the explanation after the document, so jq
// failed on it.
func TestAIExplainError_KeepsStdoutFree(t *testing.T) {
	disableColor(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ROOT CAUSE: bad tag"}}]}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv("OPENAI_BASE_URL", server.URL)
	t.Setenv(envNoCache, "1")
	resetExplainedForTest()
	t.Cleanup(resetExplainedForTest)

	var stderr string
	stdout := capture(t, &os.Stdout, func() {
		stderr = capture(t, &os.Stderr, func() { AIExplainError(true, "stdout must stay free") })
	})
	if stdout != "" || !strings.Contains(stderr, "bad tag") {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}
}
