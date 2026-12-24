package gcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

var _ deploy.LiveConfigReader = (*GcpLiveConfigReader)(nil)

// gcloudRunner runs the gcloud CLI and returns stdout and stderr apart. It is a
// field of the reader so tests need no gcloud binary.
type gcloudRunner func(ctx context.Context, args ...string) (stdout, stderr []byte, err error)

func execGcloud(ctx context.Context, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, "gcloud", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// GcpLiveConfigReader reads a Cloud Run service via read-only `gcloud run services
// describe`; with no Service it runs one `gcloud run jobs describe`.
type GcpLiveConfigReader struct {
	run     gcloudRunner
	readIAM bool // opt-in IAM policy read (CD-DEPLOY-LIVE-INGRESS-AUTH); off keeps one describe call
}

// WithIAMPolicyRead gives a copy that also reads the IAM policy after a good describe, to settle PublicInvoker.
func (r *GcpLiveConfigReader) WithIAMPolicyRead() *GcpLiveConfigReader {
	c := *r
	c.readIAM = true
	return &c
}

func NewGcpLiveConfigReader() *GcpLiveConfigReader {
	return &GcpLiveConfigReader{run: execGcloud}
}

func newGcpLiveConfigReaderWithRunner(run gcloudRunner) *GcpLiveConfigReader {
	return &GcpLiveConfigReader{run: run}
}

func (r *GcpLiveConfigReader) Provider() string { return "gcp" }

// cloudRunDescribe is a partial decode of the Knative-style JSON returned by
// gcloud run services describe.
type cloudRunDescribe struct {
	Metadata struct {
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	Spec struct {
		Template struct {
			Metadata struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
			Spec struct {
				ServiceAccountName string `json:"serviceAccountName"`
				Containers         []struct {
					Env []struct {
						Name string `json:"name"`
					} `json:"env"`
					StartupProbe  json.RawMessage `json:"startupProbe"`
					LivenessProbe json.RawMessage `json:"livenessProbe"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
}

// ReadService reads the config under the RUNTIME name: read, job-exists-not-read
// or not-found; any other gcloud failure is a read-error (ErrProviderReadFailed).
func (r *GcpLiveConfigReader) ReadService(ctx context.Context, project, region, service string) (deploy.LiveServiceConfig, error) {
	if project == "" || region == "" || service == "" {
		return deploy.LiveServiceConfig{}, fmt.Errorf("gcp: project, region and service are required")
	}
	// The name is positional: validate it and put "--" before it, so a value that
	// starts with "-" can never act as a gcloud flag.
	if err := deploy.ValidateRuntimeName(service); err != nil {
		return deploy.LiveServiceConfig{}, fmt.Errorf("gcp: describe service: %w", err)
	}
	stdout, stderr, err := r.run(ctx, "run", "services", "describe",
		"--project", project, "--region", region, "--format=json", "--quiet", "--", service)
	if err != nil {
		if isNotFoundMsg(string(stderr), service) {
			return r.readJob(ctx, project, region, service)
		}
		// Operational failure (auth, quota, permission): ErrProviderReadFailed maps
		// to 422, so the gcloud message reaches the caller.
		return readErrorConfig(service), fmt.Errorf("gcp: describe service %q: %w (%s): %w",
			service, deploy.ErrProviderReadFailed, strings.TrimSpace(string(stderr)), err)
	}

	var d cloudRunDescribe
	if err := json.Unmarshal(stdout, &d); err != nil {
		return readErrorConfig(service), fmt.Errorf("gcp: parse describe %q: %w: %w", service, deploy.ErrProviderReadFailed, err)
	}
	ann := d.Spec.Template.Metadata.Annotations
	cfg := deploy.LiveServiceConfig{
		Found:          true,
		State:          deploy.LiveStateRead,
		RuntimeName:    service,
		ServiceAccount: strings.TrimSpace(d.Spec.Template.Spec.ServiceAccountName),
		VPCConnector:   ann["run.googleapis.com/vpc-access-connector"],
		VPCEgress:      ann["run.googleapis.com/vpc-access-egress"],
	}
	for _, c := range d.Spec.Template.Spec.Containers {
		for _, e := range c.Env {
			if e.Name != "" {
				cfg.EnvKeys = append(cfg.EnvKeys, e.Name)
			}
		}
		if len(c.StartupProbe) > 0 && string(c.StartupProbe) != "null" {
			cfg.StartupProbe = true
		}
		if len(c.LivenessProbe) > 0 && string(c.LivenessProbe) != "null" {
			cfg.LivenessProbe = true
		}
	}
	cfg.Exposure = exposureOf(d.Metadata.Annotations)
	cfg.PublicInvoker, cfg.PublicInvokerReason = r.readPublicInvoker(ctx, project, region, service, d.Metadata.Annotations)
	return cfg, nil
}

// readJob runs the one read-only Job existence check after a Service miss.
func (r *GcpLiveConfigReader) readJob(ctx context.Context, project, region, name string) (deploy.LiveServiceConfig, error) {
	_, stderr, err := r.run(ctx, "run", "jobs", "describe",
		"--project", project, "--region", region, "--format=value(name)", "--quiet", "--", name)
	switch {
	case err == nil:
		return deploy.LiveServiceConfig{State: deploy.LiveStateJobExistsNotRead, RuntimeName: name}, nil
	case isJobNotFoundMsg(string(stderr), name):
		return deploy.LiveServiceConfig{State: deploy.LiveStateNotFound, RuntimeName: name}, nil
	}
	return readErrorConfig(name), fmt.Errorf("gcp: describe job %q: %w (%s): %w",
		name, deploy.ErrProviderReadFailed, strings.TrimSpace(string(stderr)), err)
}

func readErrorConfig(name string) deploy.LiveServiceConfig {
	return deploy.LiveServiceConfig{State: deploy.LiveStateReadError, RuntimeName: name}
}

// isNotFoundMsg accepts ONLY the exact gcloud miss "Cannot find service [<name>]".
// Any other message, even a not-found one, stays an error (never a hidden gap).
func isNotFoundMsg(msg, service string) bool { return isMiss(msg, "service", service) }

// isJobNotFoundMsg accepts ONLY "Cannot find job [<name>]" (measured on gcloud).
func isJobNotFoundMsg(msg, job string) bool { return isMiss(msg, "job", job) }

// isMiss matches the name WITH its brackets, so "api" never matches "[my-api]".
func isMiss(msg, kind, name string) bool {
	return name != "" && strings.Contains(strings.ToLower(msg), "cannot find "+kind+" ["+strings.ToLower(name)+"]")
}
