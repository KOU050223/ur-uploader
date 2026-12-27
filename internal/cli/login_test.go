package cli

import (
	"strings"
	"testing"
)

func TestReadCookies(t *testing.T) {
	const want = "remember_token=ab==; user_id=xy%3D--s=g"
	for name, in := range map[string]string{
		"値だけ":      "ab==\nxy%3D--s=g\n",
		"名前付き":     " remember_token=ab== \r\nuser_id=xy%3D--s=g",
		"片方だけ名前付き": "ab==\nuser_id = xy%3D--s=g\n",
	} {
		c, err := readCookies(strings.NewReader(in))
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := c.Header(); got != want {
			t.Errorf("%s: got %q", name, got)
		}
	}
	for _, in := range []string{"", "tok\n", "tok\n\n", "\nid\n", "remember_token=\nid\n"} {
		if _, err := readCookies(strings.NewReader(in)); err == nil {
			t.Errorf("%q: 足りない入力を受理した", in)
		}
	}
}
