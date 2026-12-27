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
