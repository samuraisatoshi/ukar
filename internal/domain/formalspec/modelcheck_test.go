package formalspec

import "testing"

func TestClassifyExit_MapsEveryDocumentedCode(t *testing.T) {
	cases := map[int]ResultClass{
		0: ClassOK, 1: ClassUsageError, 2: ClassRefused, 3: ClassDefect, 4: ClassLimit,
		5: ClassQualityWeak, 6: ClassOntologyGap, 7: ClassInductiveFail,
		10: ClassAssumeFalse, 11: ClassDeadlock, 12: ClassInvariant, 13: ClassTemporal, 14: ClassAssert,
		75: ClassEvalError, 76: ClassEvalError, 77: ClassEvalError,
		150: ClassSpecError, 151: ClassCfgError,
	}
	for code, want := range cases {
		if got := ClassifyExit(code); got != want {
			t.Errorf("ClassifyExit(%d) = %q, want %q", code, got, want)
		}
	}
}

func TestClassifyExit_UnknownCodeIsOther(t *testing.T) {
	for _, code := range []int{-1, 8, 9, 15, 74, 78, 149, 152, 255} {
		if got := ClassifyExit(code); got != ClassOther {
			t.Errorf("ClassifyExit(%d) = %q, want %q", code, got, ClassOther)
		}
	}
}
