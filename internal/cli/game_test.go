package cli

import (
	"strings"
	"testing"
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
