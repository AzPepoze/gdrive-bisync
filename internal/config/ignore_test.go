package config

import (
	"regexp"
	"testing"
)

func TestIgnoreNameMatchesAtAnyDepth(t *testing.T) {
	cases := []struct {
		name, path string
		want       bool
	}{
		{"*.tmp", "a.tmp", true},
		{"*.tmp", `sub\a.tmp`, true},
		{"*.tmp", "sub/a.tmpx", false},
		{"node_modules", "app/node_modules/x/y.js", true},
		{"node_modules", "my_node_modules", false},
		{"a+b (1).txt", "a+b (1).txt", true},
		{"งาน*", "งานเก่า.docx", true},
	}
	for _, test := range cases {
		if got := regexp.MustCompile(IgnorePattern(test.name)).MatchString(test.path); got != test.want {
			t.Errorf("%q on %q = %v, want %v", test.name, test.path, got, test.want)
		}
	}
}

func TestIgnoreNameReadsBackWhatWasTyped(t *testing.T) {
	for _, name := range []string{"*.tmp", "node_modules", "a+b (1).txt", "งาน*"} {
		if got := IgnoreName(IgnorePattern(name)); got != name {
			t.Errorf("read back %q, want %q", got, name)
		}
	}
	for _, pattern := range []string{`^\.git$`, `(^|.*[\\/])a|b([\\/].*|$)`} {
		if got := IgnoreName(pattern); got != pattern {
			t.Errorf("hand-written pattern %q became %q", pattern, got)
		}
	}
}
