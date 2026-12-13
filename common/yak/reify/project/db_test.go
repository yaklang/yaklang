package project

import "testing"

func TestSQLiteURIWindowsAndPosix(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`/tmp/reify/demo.sqlite`, `file:///tmp/reify/demo.sqlite`},
		{`C:/Users/V/AppData/Local/Temp/demo.sqlite`, `file:///C:/Users/V/AppData/Local/Temp/demo.sqlite`},
		{`c:/work/space dir/a.sqlite`, `file:///c:/work/space%20dir/a.sqlite`},
	}
	for _, tc := range cases {
		if got := sqliteURI(tc.in); got != tc.want {
			t.Errorf("sqliteURI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
