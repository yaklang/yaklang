package consts

import (
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func TestSSARegexpReuse(t *testing.T) {
	match := newSSARegexp()
	for _, tc := range []struct{ expr, text string }{
		{"", "a"}, {"^abc$", "abc"}, {"^abc$", "abc!"}, {"[", "abc"},
		{"^abc$", "abc"}, {"ä.+", "äx"}, {`^\d+$`, "abc"}, {`^\d+$`, "123"},
		{strings.Repeat("x", 1025), "x"}, {"^abc$", "abc"},
	} {
		got, err := match(tc.expr, tc.text)
		want, ref := regexp.MatchString(tc.expr, tc.text)
		if got != want || (err == nil) != (ref == nil) {
			t.Errorf("expression %q got %t, %v; want %t, %v", tc.expr, got, err, want, ref)
		}
	}
	var wg sync.WaitGroup
	for _, word := range []string{"left", "right", "雪"} {
		wg.Add(1)
		go func(word string) {
			defer wg.Done()
			for i := 0; i < 64; i++ {
				if ok, err := match("^"+word+"$", word); err != nil || !ok {
					t.Errorf("lost %s match: %v", word, err)
					return
				}
			}
		}(word)
	}
	wg.Wait()
}

func TestSSARegexpConnection(t *testing.T) {
	db, err := CreateSSAProjectDatabaseRaw(filepath.Join(t.TempDir(), "patterns.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pool := db.DB()
	pool.SetMaxOpenConns(1)
	for _, expr := range []string{"^a", "^b", "[", "^a", "^b", "^(a|b)$", "^z"} {
		var n int
		err := pool.QueryRow(`SELECT count(*) FROM (SELECT 'a' AS s UNION ALL SELECT 'b') WHERE s REGEXP ?`, expr).Scan(&n)
		re, ref := regexp.Compile(expr)
		if ref != nil {
			if err == nil {
				t.Fatal("invalid pattern accepted")
			}
			continue
		}
		want := 0
		for _, s := range []string{"a", "b"} {
			if re.MatchString(s) {
				want++
			}
		}
		if err != nil || n != want {
			t.Errorf("%q got %d, %v; want %d", expr, n, err, want)
		}
	}
}
