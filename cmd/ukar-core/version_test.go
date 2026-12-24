package main

import "testing"

func TestVersionRequested(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"long flag", []string{"--version"}, true},
		{"single dash long", []string{"-version"}, true},
		{"short flag", []string{"-v"}, true},
		{"among others", []string{"--addr", ":9090", "-v"}, true},
		{"empty", nil, false},
		{"unknown flags", []string{"--addr", ":9090"}, false},
		{"not a version flag", []string{"verbose"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := versionRequested(c.args); got != c.want {
				t.Errorf("versionRequested(%v) = %v, want %v", c.args, got, c.want)
			}
		})
	}
}
