package contract

import "testing"

func TestParseSemVer(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    SemVer
		wantErr bool
	}{
		{"basic", "1.2.3", SemVer{1, 2, 3}, false},
		{"v-prefix", "v2.0.0", SemVer{2, 0, 0}, false},
		{"zeros", "0.0.0", SemVer{0, 0, 0}, false},
		{"missing-patch", "1.2", SemVer{}, true},
		{"non-numeric", "a.b.c", SemVer{}, true},
		{"negative", "1.-2.3", SemVer{}, true},
		{"empty", "", SemVer{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSemVer(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseSemVer(%q): want error, got nil", tc.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSemVer(%q): unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("ParseSemVer(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSemVer_String(t *testing.T) {
	if got := (SemVer{1, 2, 3}).String(); got != "1.2.3" {
		t.Fatalf("String() = %q, want 1.2.3", got)
	}
}

func TestSemVer_Compare(t *testing.T) {
	cases := []struct {
		name string
		a, b SemVer
		want int
	}{
		{"equal", SemVer{1, 2, 3}, SemVer{1, 2, 3}, 0},
		{"major-greater", SemVer{2, 0, 0}, SemVer{1, 9, 9}, 1},
		{"major-less", SemVer{1, 0, 0}, SemVer{2, 0, 0}, -1},
		{"minor-greater", SemVer{1, 3, 0}, SemVer{1, 2, 9}, 1},
		{"patch-greater", SemVer{1, 2, 4}, SemVer{1, 2, 3}, 1},
		{"patch-less", SemVer{1, 2, 2}, SemVer{1, 2, 3}, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.Compare(tc.b); got != tc.want {
				t.Fatalf("Compare(%+v, %+v) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestSemVer_Bump(t *testing.T) {
	v := SemVer{1, 2, 3}
	cases := []struct {
		name     string
		severity BumpSeverity
		want     SemVer
	}{
		{"major-resets-minor-patch", BumpMajor, SemVer{2, 0, 0}},
		{"minor-resets-patch", BumpMinor, SemVer{1, 3, 0}},
		{"patch-increments", BumpPatch, SemVer{1, 2, 4}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := v.Bump(tc.severity)
			if err != nil {
				t.Fatalf("Bump(%s): unexpected error: %v", tc.severity, err)
			}
			if got != tc.want {
				t.Fatalf("Bump(%s) = %+v, want %+v", tc.severity, got, tc.want)
			}
			if got.Compare(v) <= 0 {
				t.Fatalf("Bump(%s) = %+v must be strictly greater than %+v", tc.severity, got, v)
			}
		})
	}
	if _, err := v.Bump("nonsense"); err != ErrInvalidBumpSeverity {
		t.Fatalf("Bump(nonsense) error = %v, want ErrInvalidBumpSeverity", err)
	}
}

func TestBumpSeverity_Valid(t *testing.T) {
	for _, s := range []BumpSeverity{BumpMajor, BumpMinor, BumpPatch} {
		if !s.Valid() {
			t.Fatalf("%s.Valid() = false, want true", s)
		}
	}
	if BumpSeverity("nonsense").Valid() {
		t.Fatal("nonsense.Valid() = true, want false")
	}
}
