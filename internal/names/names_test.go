package names

import "testing"

func TestValid(t *testing.T) {
	ok := []string{"shop", "my-app", "a", "x1", "db-01"}
	bad := []string{"", "My App", "my app", "Shop", "-x", "x-", "my_app", "a.b", "has space", stringsRepeat("a", 64)}
	for _, s := range ok {
		if !Valid(s) {
			t.Errorf("Valid(%q) = false, want true", s)
		}
	}
	for _, s := range bad {
		if Valid(s) {
			t.Errorf("Valid(%q) = true, want false", s)
		}
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"My App":   "my-app",
		"shop":     "shop",
		"DB_01":    "db-01",
		"  hi!! ":  "hi",
		"a--b":     "a-b",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatch(t *testing.T) {
	if !Match("My App", "my-app") || !Match("shop", "shop") || Match("shop", "blog") {
		t.Fatal("Match mismatch")
	}
}

func stringsRepeat(s string, n int) string {
	b := make([]byte, 0, n*len(s))
	for i := 0; i < n; i++ {
		b = append(b, s...)
	}
	return string(b)
}
