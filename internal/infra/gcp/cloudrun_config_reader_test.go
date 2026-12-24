package gcp

import "testing"

// isNotFoundMsg accepts ONLY the exact miss "Cannot find service [<name>]"; any
// other message, even a not-found one, stays an error (never a hidden gap).
func TestIsNotFoundMsg(t *testing.T) {
	cases := []struct {
		name    string
		msg     string
		service string
		want    bool
	}{
		{"gcloud current wording", "ERROR: (gcloud.run.services.describe) Cannot find service [web-portal]", "web-portal", true},
		{"cannot find service, mixed case", "CANNOT FIND SERVICE [x]", "x", true},
		{"name must match inside the brackets, not as a substring", "ERROR: (gcloud.run.services.describe) Cannot find service [my-api]", "api", false},
		{"another service name", "Cannot find service [other]", "core-api", false},
		{"missing brackets", "Cannot find service core-api", "core-api", false},
		{"generic wording naming the service is an error", "ERROR: Service [core-api] not found", "core-api", false},
		{"could not be found naming the service is an error", "The service [zip-extractor] could not be found", "zip-extractor", false},
		{"does not exist naming the service is an error", "resource core-api does not exist", "core-api", false},
		{"project NOT_FOUND with the name as a substring is an error", "ERROR: (gcloud.run.services.describe) NOT_FOUND: Project 'projects/acme-api-dev' not found. Enable run.googleapis.com", "api", false},
		{"project-level NOT_FOUND is operational", "ERROR: NOT_FOUND: Project 'projects/acme-api-x' not found or deleted.", "core-api", false},
		{"generic not found without the service name is operational", "ERROR: something not found", "core-api", false},
		{"permission denied is operational", "ERROR: (gcloud.run.services.describe) PERMISSION_DENIED: permission denied", "core-api", false},
		{"quota is operational", "ERROR: (gcloud.run.services.describe) RESOURCE_EXHAUSTED: Quota exceeded for run.googleapis.com", "api", false},
		{"reauth is operational", "ERROR: Reauthentication failed. cannot prompt during non-interactive execution", "core-api", false},
		{"empty msg", "", "core-api", false},
		{"empty service never matches", "ERROR: Cannot find service []", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isNotFoundMsg(tc.msg, tc.service); got != tc.want {
				t.Fatalf("isNotFoundMsg(%q, %q) = %v, want %v", tc.msg, tc.service, got, tc.want)
			}
		})
	}
}
