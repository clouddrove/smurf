package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, s *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// Adding a tool that writes should be a deliberate decision, so the exact set
// is pinned here.
func TestToolsAreReadOnly(t *testing.T) {
	res, err := connect(t, New("test")).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"terraform_plan": true, "terraform_drift": true, "helm_status": true, "helm_list": true, "helm_diff": true, "docker_scan": true}
	if len(res.Tools) != len(want) {
		t.Errorf("got %d tools, want %d", len(res.Tools), len(want))
	}
	for _, tool := range res.Tools {
		if !want[tool.Name] {
			t.Errorf("unexpected tool %q", tool.Name)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
}

func TestToolErrorsAreReportedAndRedacted(t *testing.T) {
	s := New("test")
	add(s, "fails", "test", fastTimeout, func(context.Context, struct{}) (struct{}, error) {
		return struct{}{}, errors.New("login failed: password=hunter2")
	})
	res, err := connect(t, s).CallTool(context.Background(), &mcp.CallToolParams{Name: "fails"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	if !res.IsError || strings.Contains(string(b), "hunter2") || !strings.Contains(string(b), "login failed") {
		t.Errorf("result = %s", b)
	}
}

func TestHelmDiffNeedsItsInputs(t *testing.T) {
	res, err := connect(t, New("test")).CallTool(context.Background(), &mcp.CallToolParams{
		Name: "helm_diff", Arguments: map[string]any{"release": "api", "namespace": "", "chart": "./chart"},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	if !res.IsError || !strings.Contains(string(b), "are required") {
		t.Errorf("result = %s", b)
	}
}

func TestLimit(t *testing.T) {
	kept, omitted := limit(make([]int, maxItems+3))
	if len(kept) != maxItems || omitted != 3 {
		t.Errorf("kept %d, omitted %d", len(kept), omitted)
	}
	if kept, _ := limit[int](nil); kept == nil {
		t.Error("nil should become an empty list so it encodes as []")
	}
}
