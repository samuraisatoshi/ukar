package cloudprovider

// GCP environment variable names — canonical source of truth for all infra adapters.
// Never hardcode these strings outside this file.
const (
	// GCPProjectEnvVar is the standard GCP project identifier env var.
	// All infra adapters must read project ID via os.Getenv(cloudprovider.GCPProjectEnvVar).
	GCPProjectEnvVar = "GOOGLE_CLOUD_PROJECT"

	// GCPCredentialsEnvVar is the Application Default Credentials (ADC) path env var.
	// Service accounts keys (GCP_SA_KEY_JSON) are not used — ADC-only policy.
	GCPCredentialsEnvVar = "GOOGLE_APPLICATION_CREDENTIALS"
)
