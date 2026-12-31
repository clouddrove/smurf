package cmd

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pterm/pterm"
)

func TestRedErrors(t *testing.T) {
	var out strings.Builder
	w := redErrors{&out}
	for in, want := range map[string]string{
		"Error: no chart\n  at line 3\n": pterm.Red("Error: no chart") + "\n  at line 3\n",
		"Usage: smurf\n":                 "Usage: smurf\n",
	} {
		out.Reset()
		if n, err := fmt.Fprint(w, in); err != nil || n != len(in) || out.String() != want {
			t.Errorf("%q was written as %q (%d, %v)", in, out.String(), n, err)
		}
	}
}
