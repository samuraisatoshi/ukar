package secsurface

// firebase_params.go — the params of the firebase_rules detector (CD-SECSURF-FIREBASE-PR-GATE).
// service names the firebase.json key; rule names the open pattern that fails.

import "fmt"

// Firebase services, as firebase.json names them.
const (
	FirebaseDatabase  = "database"
	FirebaseFirestore = "firestore"
	FirebaseStorage   = "storage"
)

// Firebase rules that the detector finds.
const (
	// RuleMissingRules: firebase.json names a target of the service with no rules file, or a rules file that is not in the commit.
	RuleMissingRules = "missing_rules"
	// RuleOpenRoot: an RTDB rules file sets the root .read or .write to true.
	RuleOpenRoot = "open_root"
	// RuleAllowIfTrue: a Firestore or Storage rule allows with if true, or with no condition.
	RuleAllowIfTrue = "allow_if_true"
	// RuleTestMode: a Firestore or Storage rule opens access until a date (request.time < timestamp.date).
	RuleTestMode = "test_mode"
)

// firebaseRulesFor gives the rules each service accepts.
var firebaseRulesFor = map[string]map[string]bool{
	FirebaseDatabase:  {RuleMissingRules: true, RuleOpenRoot: true},
	FirebaseFirestore: {RuleMissingRules: true, RuleAllowIfTrue: true, RuleTestMode: true},
	FirebaseStorage:   {RuleMissingRules: true, RuleAllowIfTrue: true, RuleTestMode: true},
}

func validateFirebaseRules(id string, p map[string]string) error {
	rules, ok := firebaseRulesFor[p["service"]]
	if !ok {
		return fmt.Errorf("%w: check %s: firebase_rules needs service database, firestore or storage, not %q", ErrPackInvalid, id, p["service"])
	}
	if !rules[p["rule"]] {
		return fmt.Errorf("%w: check %s: firebase_rules rule %q is not valid for service %s", ErrPackInvalid, id, p["rule"], p["service"])
	}
	return nil
}
