package icg

import (
	"errors"
	"strings"
	"testing"
)

func sampleTBox() TBox {
	return TBox{
		Version: 1,
		Classes: map[string]TBoxClass{
			"resource":  {Abstract: true},
			"datastore": {Parent: "resource", Abstract: true},
			"sql":       {Parent: "datastore"},
			"workload":  {Parent: "resource", Abstract: true},
		},
		Types:     map[string]string{"cloud_sql_instance": "sql", "redis": "datastore", "service": "workload"},
		Providers: map[string][]string{"gcp": {"cloud_sql_instance", "redis", "service"}},
		Relations: map[string]string{"runs_as": "uses"},
		Severity:  map[string]string{"violation": "high", "warning": "medium"},
	}
}

func TestTBoxValidateRefusesBadFiles(t *testing.T) {
	cases := map[string]struct {
		mutate func(*TBox)
		want   string
	}{
		"unknown parent":     {func(x *TBox) { x.Classes["sql"] = TBoxClass{Parent: "nosql"} }, `unknown parent "nosql"`},
		"self cycle":         {func(x *TBox) { x.Classes["resource"] = TBoxClass{Parent: "resource"} }, "subclass cycle"},
		"two-class cycle":    {func(x *TBox) { x.Classes["resource"] = TBoxClass{Parent: "sql"} }, "subclass cycle"},
		"type unknown class": {func(x *TBox) { x.Types["bucket"] = "blob" }, `maps to unknown class "blob"`},
		"empty relation":     {func(x *TBox) { x.Relations["reads_secret"] = "" }, "no parent relation"},
		"bad severity":       {func(x *TBox) { x.Severity["violation"] = "blocker" }, "unknown report severity"},
		"no version":         {func(x *TBox) { x.Version = 0 }, "version 0"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			x := sampleTBox()
			tc.mutate(&x)
			err := x.Validate()
			if !errors.Is(err, ErrTBoxInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want ErrTBoxInvalid with %q, got %v", tc.want, err)
			}
		})
	}
	if err := sampleTBox().Validate(); err != nil {
		t.Fatalf("the sample must pass: %v", err)
	}
}

func TestTBoxIsAFollowsSubclasses(t *testing.T) {
	x := sampleTBox()
	cases := []struct {
		typeID, class string
		want          bool
	}{
		{"cloud_sql_instance", "sql", true},
		{"cloud_sql_instance", "datastore", true},
		{"cloud_sql_instance", "resource", true},
		{"redis", "datastore", true},
		{"redis", "sql", false},
		{"service", "datastore", false},
		{"unmapped", "resource", false},
		{"redis", "unknown", false},
	}
	for _, c := range cases {
		if got := x.IsA(c.typeID, c.class); got != c.want {
			t.Errorf("IsA(%q, %q) = %v, want %v", c.typeID, c.class, got, c.want)
		}
	}
}
