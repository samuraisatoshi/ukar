package icg

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestValidateNoCredentialShapedValues_RealAuditedCasesPass exercises the
// exact 3 metadata shapes found safe in the CD-ICG-SECRET-REDACTION-HARDENING
// audit (667 real entities, dev/qa/prod/smoke-ep115) — a key-name denylist
// would have rejected all three; shape-based detection must accept them.
func TestValidateNoCredentialShapedValues_RealAuditedCasesPass(t *testing.T) {
	cases := []struct {
		name string
		meta string
	}{
		{"secret_env_vars references Secret Manager names, not values", `{"secret_env_vars":{"REDIS_URI":"redis-uri","ATLAS_OIDC_TOKEN_RESOURCE":"atlas-oidc"}}`},
		{"connection_string is an SRV hostname, no embedded userinfo", `{"connection_string":"mongodb+srv://acme-api-qa.bpqmpp.mongodb.net"}`},
		{"auth names the method, not a credential", `{"auth":"OIDC"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateNoCredentialShapedValues(json.RawMessage(tc.meta)); err != nil {
				t.Errorf("ValidateNoCredentialShapedValues(%s) = %v, want nil (audited-safe real case)", tc.meta, err)
			}
		})
	}
}

func TestValidateNoCredentialShapedValues_DetectsCredentialShapes(t *testing.T) {
	cases := []struct {
		name string
		meta string
	}{
		{"PEM private key", `{"key":"-----BEGIN RSA PRIVATE KEY-----\nMIIEow...\n-----END RSA PRIVATE KEY-----"}`}, // hygiene:synthetic-test-fixture
		{"URI with embedded user:pass", `{"uri":"postgres://admin:S3cr3t@db.internal:5432/app"}`},
		{"JWT-shaped token", `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"}`},
		{"Google API key", `{"key":"` + "AIza" + `SyD-9tSrke72PouQMnMX-a7eZSW0jkFMBWY"}`},
		{"AWS access key", `{"key":"` + "AKIA" + `IOSFODNN7EXAMPLE"}`},
		{"nested inside an object", `{"secret_env_vars":{"DB_URL":"postgres://admin:S3cr3t@db.internal:5432/app"}}`},
		{"nested inside an array", `{"keys":["AKIAIOSFODNN7EXAMPLE"]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateNoCredentialShapedValues(json.RawMessage(tc.meta))
			if err == nil {
				t.Fatalf("ValidateNoCredentialShapedValues(%s) = nil, want ErrCredentialShapedMetadata", tc.meta)
			}
			if !errors.Is(err, ErrCredentialShapedMetadata) {
				t.Errorf("error = %v, want wrapping ErrCredentialShapedMetadata", err)
			}
		})
	}
}

func TestValidateNoCredentialShapedValues_EmptyOrNilIsValid(t *testing.T) {
	for _, meta := range []json.RawMessage{nil, json.RawMessage(""), json.RawMessage("{}")} {
		if err := ValidateNoCredentialShapedValues(meta); err != nil {
			t.Errorf("ValidateNoCredentialShapedValues(%q) = %v, want nil", meta, err)
		}
	}
}

