package tui

import (
	"slices"
	"testing"
)

func TestDroppedPaths(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"empty", "", nil},
		{"blank lines", "  \n \t ", nil},
		{"one path", `C:\a\b.json`, []string{`C:\a\b.json`}},
		{"one path with spaces", `C:\Program Files\my file.json`, []string{`C:\Program Files\my file.json`}},
		{"two paths separated by a space", `C:\a.json C:\b.json`, []string{`C:\a.json`, `C:\b.json`}},
		{"two paths separated by a newline", "C:\\a.json\nC:\\b.json\n", []string{`C:\a.json`, `C:\b.json`}},
		{"double quoted with spaces", `"C:\a b.json"`, []string{`C:\a b.json`}},
		{"single quoted with spaces", `'C:\a b.json'`, []string{`C:\a b.json`}},
		{"two double quoted", `"C:\a b.json" "C:\c.json"`, []string{`C:\a b.json`, `C:\c.json`}},
		{"quoted paths on lines", "\"C:\\a.json\"\n\"C:\\b.json\"", []string{`C:\a.json`, `C:\b.json`}},
		{"quoted then unquoted", `"C:\Program Files\x.json" C:\y.json`, []string{`C:\Program Files\x.json`, `C:\y.json`}},
		{"unquoted then quoted", `C:\a.json "C:\b c.json"`, []string{`C:\a.json`, `C:\b c.json`}},
		{"powershell call operator", `& 'C:\a b.json'`, []string{`C:\a b.json`}},
		{"file url", `file:///C:/Users/a%20b/x.json`, []string{`C:/Users/a b/x.json`}},
		{"unix path with spaces", `/home/me/my file.json`, []string{`/home/me/my file.json`}},
		{"thai folder and name", `C:\ไทย\ไฟล์ ทดสอบ.json`, []string{`C:\ไทย\ไฟล์ ทดสอบ.json`}},
		{"two thai paths on drives", `C:\ไทย\a.json D:\ไฟล์ ทดสอบ.json`, []string{`C:\ไทย\a.json`, `D:\ไฟล์ ทดสอบ.json`}},
		{"empty quotes are skipped", `"" "C:\a.json"`, []string{`C:\a.json`}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := DroppedPaths(test.text)
			if !slices.Equal(got, test.want) {
				t.Fatalf("DroppedPaths(%q) = %q, want %q", test.text, got, test.want)
			}
		})
	}
}
