package cli

import (
	"strings"
	"testing"

	"github.com/KOU050223/ur-uploader/internal/unityroom"
)

func TestConfirm(t *testing.T) {
	for in, ok := range map[string]bool{"y\n": true, "YES\n": true, "\n": false, "n\n": false, "": false} {
		if err := confirm(strings.NewReader(in), true, "?"); (err == nil) != ok {
			t.Errorf("%q: err = %v", in, err)
		}
	}
	if err := confirm(strings.NewReader("y\n"), false, "?"); err == nil {
		t.Error("端末でないのに承認した")
	}
}

func TestCountOnlyStored(t *testing.T) {
	stored := []unityroom.StoredFile{{Path: "a"}, {Path: "old/b"}}
	if n := countOnlyStored(stored, []unityroom.LocalFile{{Path: "a"}, {Path: "new"}}); n != 1 {
		t.Errorf("n = %d", n)
	}
}

func TestParseMemory(t *testing.T) {
	for in, want := range map[string]int{"256": 256, "512MB": 512, "1gb": 1024, " 2 GB ": 2048,
		"": 0, "0": 0, "-1": 0, "1.5GB": 0, "abc": 0, "99999999999999999999": 0} {
		if got, err := parseMemory(in); got != want || (err == nil) != (want > 0) {
			t.Errorf("%q: got %d, err %v", in, got, err)
		}
	}
}
