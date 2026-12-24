package domainmap

import "testing"

func TestSameRootPath(t *testing.T) {
	cases := []struct {
		name string
		a, b []string
		want bool
	}{
		{"identical", []string{"/repo"}, []string{"/repo"}, true},
		{"spelling and case", []string{"/REPO/api/"}, []string{"/repo/api"}, true},
		{"one form of several matches", []string{"/a", "/real/repo"}, []string{"/b", "/real/repo"}, true},
		{"different roots", []string{"/repo/a"}, []string{"/repo/b"}, false},
		{"empty paths never match each other", []string{""}, []string{""}, false},
		{"nothing to compare", nil, []string{"/repo"}, false},
	}
	for _, c := range cases {
		if got := SameRootPath(c.a, c.b); got != c.want {
			t.Errorf("%s: SameRootPath(%v, %v) = %v, want %v", c.name, c.a, c.b, got, c.want)
		}
	}
}
