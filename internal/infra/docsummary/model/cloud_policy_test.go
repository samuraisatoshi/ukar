package model_test

import (
	"errors"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/infra/docsummary/model"
)

func TestCloudSuffixPolicy_LocalAllowed(t *testing.T) {
	p := model.NewCloudSuffixPolicy(false)
	for _, name := range []string{"gemma4:12b-mlx", "llama3", "qwen3:8b", "cloudy-model", "my-cloud-model:7b"} {
		if err := p.Allow(name); err != nil {
			t.Errorf("Allow(%q) = %v, want nil", name, err)
		}
	}
}

func TestCloudSuffixPolicy_CloudDeniedByDefault(t *testing.T) {
	p := model.NewCloudSuffixPolicy(false)
	for _, name := range []string{"gpt-oss:20b-cloud", "qwen3-coder:480b-cloud"} {
		if err := p.Allow(name); !errors.Is(err, ds.ErrEgressDenied) {
			t.Errorf("Allow(%q) = %v, want ds.ErrEgressDenied", name, err)
		}
	}
}

func TestCloudSuffixPolicy_CloudAllowedWhenTrue(t *testing.T) {
	p := model.NewCloudSuffixPolicy(true)
	for _, name := range []string{"gpt-oss:20b-cloud", "gemma4:12b-mlx"} {
		if err := p.Allow(name); err != nil {
			t.Errorf("Allow(%q) = %v, want nil", name, err)
		}
	}
}

func TestCloudSuffixPolicy_ErrorNamesModel(t *testing.T) {
	err := model.NewCloudSuffixPolicy(false).Allow("gpt-oss:20b-cloud")
	if err == nil || !strings.Contains(err.Error(), "gpt-oss:20b-cloud") {
		t.Errorf("err = %v, want it to name the model", err)
	}
}

func TestCloudSuffixPolicy_IgnoresCaseAndEdgeSpaces(t *testing.T) {
	p := model.NewCloudSuffixPolicy(false)
	for _, name := range []string{"GPT-OSS:20B-CLOUD", " gpt-oss:20b-cloud "} {
		if err := p.Allow(name); !errors.Is(err, ds.ErrEgressDenied) {
			t.Errorf("Allow(%q) = %v, want ds.ErrEgressDenied", name, err)
		}
	}
}

func TestCloudSuffixPolicy_NilReceiverDeniesCloud(t *testing.T) {
	var p *model.CloudSuffixPolicy
	if err := p.Allow("gpt-oss:20b-cloud"); !errors.Is(err, ds.ErrEgressDenied) {
		t.Errorf("Allow(cloud) = %v, want ds.ErrEgressDenied", err)
	}
	if err := p.Allow("gemma4:12b-mlx"); err != nil {
		t.Errorf("Allow(local) = %v, want nil", err)
	}
}
