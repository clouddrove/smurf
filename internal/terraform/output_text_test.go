package terraform

import "testing"

func TestOutputText(t *testing.T) {
	for in, want := range map[string]string{`"eu-west-1"`: "eu-west-1", `["a","b"]`: `["a","b"]`, `3`: "3", `"100%d"`: "100%d"} {
		if got := outputText([]byte(in)); got != want {
			t.Errorf("outputText(%s) = %q, want %q", in, got, want)
		}
	}
}
