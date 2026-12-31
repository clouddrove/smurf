package terraform

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestInOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dir := range []string{"app", "db", "dns", "net"} {
		if err := os.Mkdir(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir+"/main.tf", "")
	}
	dependsOn := map[string][]string{"app": {"./db"}, "db": {"net"}}
	for name, tc := range map[string]struct {
		dirs    []string
		reverse bool
		fail    string
		want    string
	}{
		"apply":                      {dirs: []string{"*"}, want: "dns net db app"},
		"destroy":                    {dirs: []string{"*"}, reverse: true, want: "app db dns net"},
		"a gap in the chain":         {dirs: []string{"app", "net"}, want: "net app"},
		"a failure stops dependents": {dirs: []string{"*"}, fail: "net", want: "dns net"},
		"also in destroy":            {dirs: []string{"*"}, reverse: true, fail: "app", want: "app dns"},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			err := InOrder(tc.dirs, dependsOn, tc.reverse, func(dir string) error {
				ran = append(ran, dir)
				if dir == tc.fail {
					return errors.New("broken")
				}
				return nil
			})
			if got := strings.Join(ran, " "); got != tc.want || (err != nil) != (tc.fail != "") {
				t.Errorf("ran %q with error %v, want %q", got, err, tc.want)
			}
		})
	}
	for name, bad := range map[string]map[string][]string{
		"circle":  {"app": {"db"}, "db": {"app"}},
		"itself":  {"app": {"app"}},
		"unknown": {"app": {"databse"}},
	} {
		if _, _, err := orderDirs([]string{"app", "db"}, bad, false); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if got, _, _ := orderDirs([]string{"net", "app"}, nil, false); !slices.Equal(got, []string{"net", "app"}) {
		t.Errorf("without dependsOn the order changes: %v", got)
	}
}
