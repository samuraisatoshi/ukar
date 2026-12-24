package workspace

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func sampleVocab() *TechVocab {
	return &TechVocab{
		Version: 1, Classes: []string{"language", "cloud"}, Layers: []string{"platform", "stack"}, Platforms: []string{"gcp", "aws"},
		Techs: map[string]Tech{
			"go":     {Class: "language", Layer: "stack", Aliases: []string{"golang"}},
			"gcp":    {Class: "cloud", Layer: "platform", Platform: "gcp", Aliases: []string{"google cloud"}},
			"aws":    {Class: "cloud", Layer: "platform", Platform: "aws"},
			"python": {Class: "language", Layer: "stack"},
		},
		DeployTargets: map[string]string{"gcp-cloud-run": "gcp", "none": ""},
	}
}

func TestTechVocabValidateRefusesBadFiles(t *testing.T) {
	cases := map[string]struct {
		mutate func(*TechVocab)
		want   string
	}{
		"shared alias": {func(v *TechVocab) {
			v.Techs["python"] = Tech{Class: "language", Layer: "stack", Aliases: []string{"golang"}}
		}, `alias "golang" is used by`},
		"alias with case": {func(v *TechVocab) {
			v.Techs["python"] = Tech{Class: "language", Layer: "stack", Aliases: []string{"Py"}}
		}, "not normalized"},
		"alias with comma": {func(v *TechVocab) {
			v.Techs["python"] = Tech{Class: "language", Layer: "stack", Aliases: []string{"py,py3"}}
		}, "not normalized"},
		"unknown class":       {func(v *TechVocab) { v.Techs["python"] = Tech{Class: "snake", Layer: "stack"} }, `unknown class "snake"`},
		"unknown layer":       {func(v *TechVocab) { v.Techs["python"] = Tech{Class: "language", Layer: "genome"} }, `unknown layer "genome"`},
		"unknown platform":    {func(v *TechVocab) { v.Techs["python"] = Tech{Class: "language", Layer: "stack", Platform: "heroku"} }, `unknown platform "heroku"`},
		"target bad platform": {func(v *TechVocab) { v.DeployTargets["x"] = "heroku" }, `deploy target "x"`},
		"no version":          {func(v *TechVocab) { v.Version = 0 }, "version 0"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			v := sampleVocab()
			tc.mutate(v)
			err := v.Validate()
			if !errors.Is(err, ErrTechVocabInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want ErrTechVocabInvalid with %q, got %v", tc.want, err)
			}
		})
	}
}

func TestTechVocabRead(t *testing.T) {
	v := sampleVocab()
	if err := v.Validate(); err != nil {
		t.Fatalf("sample: %v", err)
	}
	kinds := func(r StackReading) []string {
		var out []string
		for _, f := range r.Findings {
			out = append(out, f.Kind+":"+f.Value)
		}
		return out
	}
	cases := []struct {
		name      string
		stack     []string
		target    DeployTarget
		techs     []string
		platforms []string
		source    string
		findings  []string
	}{
		{"comma list and spaces", []string{" Go ,  Google   Cloud", "golang"}, "", []string{"gcp", "go"}, []string{"gcp"}, PlatformFromTechs, nil},
		{"case folds", []string{"Python", "python", "PYTHON"}, "", []string{"python"}, []string{}, PlatformFromNone, []string{"platform_missing:"}},
		{"unknown kept once", []string{"Go", "Zig", "zig"}, "", []string{"go"}, []string{}, PlatformFromNone, []string{"unknown_tech:Zig", "platform_missing:"}},
		{"two platforms", []string{"GCP", "AWS"}, "", []string{"aws", "gcp"}, []string{"aws", "gcp"}, PlatformFromTechs, []string{"platform_ambiguous:aws,gcp"}},
		{"deploy target wins", []string{"AWS"}, "gcp-cloud-run", []string{"aws"}, []string{"gcp"}, PlatformFromDeployTarget, nil},
		{"target none declares no platform", []string{"GCP"}, DeployNone, []string{"gcp"}, []string{}, PlatformFromDeployTarget, nil},
		{"unknown target fails closed", []string{"GCP"}, "heroku", []string{"gcp"}, []string{}, PlatformFromNone, []string{"unknown_deploy_target:heroku"}},
		{"empty entries", []string{"", " , "}, "", []string{}, []string{}, PlatformFromNone, []string{"platform_missing:"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := v.Read(c.stack, c.target)
			if !reflect.DeepEqual(r.Techs, c.techs) || !reflect.DeepEqual(r.Platforms, c.platforms) || r.PlatformSource != c.source {
				t.Fatalf("got techs %v platforms %v source %q", r.Techs, r.Platforms, r.PlatformSource)
			}
			if got := kinds(r); !reflect.DeepEqual(got, c.findings) {
				t.Fatalf("findings: want %v, got %v", c.findings, got)
			}
		})
	}
}
