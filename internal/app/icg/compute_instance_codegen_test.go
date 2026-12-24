package icgapp_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// computeInstanceTemplateBody mirrors config/icg-templates/compute_instance.tf.tmpl
// (CD-ICG-COMPUTE-INSTANCE-GPU-TYPE) — not a simplified fake, so a regression
// in the real conditional guest_accelerator block is caught here.
const computeInstanceTemplateBody = `resource "google_compute_instance" "{{.Name}}" {
  name         = "{{.Name}}"
  project      = "{{if .Meta.project}}{{.Meta.project}}{{else}}{{.Env}}{{end}}"
  zone         = "{{if .Meta.zone}}{{.Meta.zone}}{{else}}us-central1-a{{end}}"
  machine_type = "{{if .Meta.machine_type}}{{.Meta.machine_type}}{{else}}e2-medium{{end}}"

  boot_disk {
    initialize_params {
      image = "{{if .Meta.image}}{{.Meta.image}}{{else}}debian-cloud/debian-12{{end}}"
    }
  }

  network_interface {
{{if .Meta.subnet}}    subnetwork = "{{.Meta.subnet}}"
{{else}}    network = "default"
{{end}}  }

{{if .Meta.service_account}}  service_account {
    email  = "{{.Meta.service_account}}"
    scopes = ["cloud-platform"]
  }
{{end}}{{if .Meta.gpu_type}}  guest_accelerator {
    type  = "{{.Meta.gpu_type}}"
    count = {{if .Meta.gpu_count}}{{.Meta.gpu_count}}{{else}}1{{end}}
  }

  scheduling {
    on_host_maintenance = "TERMINATE"
    automatic_restart   = false
  }
{{end}}}
`

func TestICGCodegen_ComputeInstance_WithoutGPU_OmitsAcceleratorBlock(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{
		ID: "vm-1", TypeID: "compute_instance", Env: "prod", Name: "worker-1",
		Metadata: []byte(`{"machine_type":"n2-standard-4","zone":"us-east1-b"}`),
	})
	store.templates["compute_instance"] = icg.Template{EntityType: "compute_instance", TemplateBody: computeInstanceTemplateBody}

	codegen := icgapp.NewICGCodegen(store)
	outDir := t.TempDir()
	if _, err := codegen.Compile(context.Background(), testWorkspaceID, "prod", outDir, nil); err != nil {
		t.Fatalf("Compile: %v", err)
	}

	content := mustReadFile(t, filepath.Join(outDir, "compute_instance.tf"))
	if !strings.Contains(content, `machine_type = "n2-standard-4"`) {
		t.Errorf("missing machine_type override:\n%s", content)
	}
	if !strings.Contains(content, `zone         = "us-east1-b"`) {
		t.Errorf("missing zone override:\n%s", content)
	}
	if strings.Contains(content, "guest_accelerator") {
		t.Errorf("guest_accelerator block must be omitted when gpu_type is unset, got:\n%s", content)
	}
	if !strings.Contains(content, `network = "default"`) {
		t.Errorf("missing default network fallback when subnet is unset:\n%s", content)
	}
}

func TestICGCodegen_ComputeInstance_WithGPU_EmitsAcceleratorBlock(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{
		ID: "vm-gpu-1", TypeID: "compute_instance", Env: "prod", Name: "gpu-worker",
		Metadata: []byte(`{"machine_type":"a2-highgpu-1g","gpu_type":"nvidia-tesla-a100","gpu_count":2,"subnet":"projects/p1/regions/us-east1/subnetworks/main"}`),
	})
	store.templates["compute_instance"] = icg.Template{EntityType: "compute_instance", TemplateBody: computeInstanceTemplateBody}

	codegen := icgapp.NewICGCodegen(store)
	outDir := t.TempDir()
	if _, err := codegen.Compile(context.Background(), testWorkspaceID, "prod", outDir, nil); err != nil {
		t.Fatalf("Compile: %v", err)
	}

	content := mustReadFile(t, filepath.Join(outDir, "compute_instance.tf"))
	if !strings.Contains(content, `type  = "nvidia-tesla-a100"`) {
		t.Errorf("missing gpu_type in guest_accelerator block:\n%s", content)
	}
	if !strings.Contains(content, "count = 2") {
		t.Errorf("missing gpu_count in guest_accelerator block:\n%s", content)
	}
	if !strings.Contains(content, `subnetwork = "projects/p1/regions/us-east1/subnetworks/main"`) {
		t.Errorf("missing explicit subnet override:\n%s", content)
	}
	if strings.Contains(content, `network = "default"`) {
		t.Errorf("must not fall back to default network when subnet is explicit:\n%s", content)
	}
}
