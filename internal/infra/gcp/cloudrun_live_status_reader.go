package gcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
)

// CloudRunLiveStatusReader reads a Cloud Run service's rich observed/live
// status via the read-only gcloud CLI (`gcloud run services describe
// --format=json`) for the ICG (Infrastructure Config Graph) bounded context.
// It matches icgapp.LiveStatusReader's method signature structurally — this
// package does not import icgapp to avoid a gcp -> icgapp import cycle; the
// adapter/wiring lives in CD-ICG-LIVE-STATUS-COLLECT-T04.
type CloudRunLiveStatusReader struct{}

// NewCloudRunLiveStatusReader constructs a CloudRunLiveStatusReader.
func NewCloudRunLiveStatusReader() *CloudRunLiveStatusReader { return &CloudRunLiveStatusReader{} }

// cloudRunLiveDescribe is a partial decode of the Knative-style JSON returned
// by `gcloud run services describe`, covering the fields
// CloudRunLiveStatusReader.ReadLiveStatus surfaces as observed state. This is
// broader than cloudRunDescribe (cloudrun_config_reader.go), which only
// covers VPC connector/egress/env keys/probes for the deploy bounded context.
type cloudRunLiveDescribe struct {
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
					Image     string `json:"image"`
					Resources struct {
						Limits struct {
							CPU    string `json:"cpu"`
							Memory string `json:"memory"`
						} `json:"limits"`
					} `json:"resources"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		URL                     string `json:"url"`
		LatestReadyRevisionName string `json:"latestReadyRevisionName"`
	} `json:"status"`
}

// ReadLiveStatus returns the observed Cloud Run service fields (image,
// resource limits, scaling annotations, ingress, service account, URL,
// latest ready revision) as a generic map, ready to be stashed under an ICG
// entity's Metadata["_observed"]. found=false means the service doesn't
// exist in Cloud Run (a finding, not an error) — mirrors
// GcpLiveConfigReader.ReadService's Found:false convention. Individual JSON
// fields absent from the describe output become empty strings in the
// returned map rather than errors: not every service sets every field.
func (r *CloudRunLiveStatusReader) ReadLiveStatus(ctx context.Context, project, region, name string) (map[string]any, bool, error) {
	if project == "" || region == "" || name == "" {
		return nil, false, fmt.Errorf("gcp: project, region and name are required")
	}
	cmd := exec.CommandContext(ctx, "gcloud", "run", "services", "describe", name,
		"--project", project, "--region", region, "--format=json", "--quiet")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if isNotFoundMsg(stderr.String(), name) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("gcp: describe %s: %w", name, err)
	}

	var d cloudRunLiveDescribe
	if err := json.Unmarshal(stdout.Bytes(), &d); err != nil {
		return nil, false, fmt.Errorf("gcp: parse describe %s: %w", name, err)
	}

	var image, cpu, memory string
	if len(d.Spec.Template.Spec.Containers) > 0 {
		c := d.Spec.Template.Spec.Containers[0]
		image = c.Image
		cpu = c.Resources.Limits.CPU
		memory = c.Resources.Limits.Memory
	}
	templateAnn := d.Spec.Template.Metadata.Annotations
	serviceAnn := d.Metadata.Annotations

	fields := map[string]any{
		"image":                 image,
		"cpu":                   cpu,
		"memory":                memory,
		"min_instances":         templateAnn["autoscaling.knative.dev/minScale"],
		"max_instances":         templateAnn["autoscaling.knative.dev/maxScale"],
		"ingress":               serviceAnn["run.googleapis.com/ingress"],
		"service_account":       d.Spec.Template.Spec.ServiceAccountName,
		"url":                   d.Status.URL,
		"latest_ready_revision": d.Status.LatestReadyRevisionName,
	}
	return fields, true, nil
}

