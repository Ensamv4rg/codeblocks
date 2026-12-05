package github

import "testing"

func TestParseRepo(t *testing.T) {
	ok := map[string][3]string{
		"facebook/react":                              {"facebook", "react", ""},
		"https://github.com/facebook/react":           {"facebook", "react", ""},
		"https://github.com/facebook/react.git":       {"facebook", "react", ""},
		"github.com/facebook/react/tree/v18.2.0":      {"facebook", "react", "v18.2.0"},
		"https://github.com/a-b/c.d/tree/feature/x-1": {"a-b", "c.d", "feature/x-1"},
		"git@github.com:owner/name.git":               {"owner", "name", ""},
		"  owner/name/  ":                             {"owner", "name", ""},
	}
	for in, want := range ok {
		o, n, r, err := ParseRepo(in)
		if err != nil || o != want[0] || n != want[1] || r != want[2] {
			t.Errorf("ParseRepo(%q) = %q %q %q %v, want %v", in, o, n, r, err, want)
		}
	}
	for _, bad := range []string{"", "react", "a/b/c", "../x", "owner/..", "https://gitlab.com/a/b", "a b/c", "owner/name;rm"} {
		if _, _, _, err := ParseRepo(bad); err == nil {
			t.Errorf("ParseRepo(%q) should fail", bad)
		}
	}
	if ValidRef("main..evil") || ValidRef("a b") || !ValidRef("release/1.2") {
		t.Error("ValidRef")
	}
}
