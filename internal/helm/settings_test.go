package helm

import (
	"strings"
	"testing"
)

func TestBadSettingHidesTheValue(t *testing.T) {
	for _, bad := range [][]string{{"password[x]=hunter2"}, {"password=a", "hunter2"}} {
		for _, args := range [][2][]string{{bad, nil}, {nil, bad}} {
			_, err := loadAndMergeValuesWithSets(nil, args[0], args[1], false)
			if err == nil || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%v: the error is missing or shows a value: %v", bad, err)
			}
		}
	}
}
