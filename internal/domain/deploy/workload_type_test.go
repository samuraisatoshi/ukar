package deploy

import "testing"

func TestValidateWorkloadType(t *testing.T) {
	valid := []WorkloadType{"", "cloud-run", "go-binary", "static-site"}
	for _, wt := range valid {
		if msg := ValidateWorkloadType(wt); msg != "" {
			t.Errorf("ValidateWorkloadType(%q) = %q, want empty", wt, msg)
		}
	}

	if msg := ValidateWorkloadType("unknown-type"); msg == "" {
		t.Error("ValidateWorkloadType(unknown-type) = empty, want error")
	}
}

func TestEffectiveWorkloadType(t *testing.T) {
	if got := (Manifest{}).EffectiveWorkloadType(); got != WorkloadCloudRun {
		t.Errorf("empty manifest EffectiveWorkloadType = %q, want cloud-run", got)
	}
	m := Manifest{WorkloadType: WorkloadGoBinary}
	if got := m.EffectiveWorkloadType(); got != WorkloadGoBinary {
		t.Errorf("EffectiveWorkloadType = %q, want go-binary", got)
	}
}

func TestManifestValidateWorkloadType(t *testing.T) {
	m := Manifest{Service: "svc", Env: "staging", WorkloadType: "bogus"}
	problems := m.Validate()
	if len(problems) == 0 {
		t.Error("Validate() with unknown workload_type should return problems")
	}

	m2 := Manifest{Service: "svc", Env: "staging", WorkloadType: WorkloadGoBinary}
	problems2 := m2.Validate()
	for _, p := range problems2 {
		if p != "" && contains(p, "workload_type") {
			t.Errorf("Validate() with valid workload_type go-binary returned unexpected problem: %q", p)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsStr(s, sub))
}

func containsStr(s, sub string) bool {
	for i := range s {
		if i+len(sub) <= len(s) && s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
