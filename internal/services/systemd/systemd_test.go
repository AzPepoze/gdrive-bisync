package systemd

import "testing"

func TestQuoteExecPathEscapesSystemdSpecialCharacters(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/gdrive-bisync":  `"/usr/bin/gdrive-bisync"`,
		"/home/me/My Apps/gdrive": `"/home/me/My Apps/gdrive"`,
		`/tmp/a"b\c%d$e`:          `"/tmp/a\"b\\c%%d$$e"`,
	}
	for input, expected := range cases {
		if actual := quoteExecPath(input); actual != expected {
			t.Fatalf("quoteExecPath(%q) = %q, want %q", input, actual, expected)
		}
	}
}
