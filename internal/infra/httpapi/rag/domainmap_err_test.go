package raghttp

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// An unsupported language is a client error (422), not a missing feature (501) (CD-DOMAINMAP-JAVA).
func TestDomainErr_UnsupportedLanguageIs422(t *testing.T) {
	wrapped := fmt.Errorf("analyze: extract: %w", fmt.Errorf("%w: %q", domainmap.ErrUnsupportedLanguage, "cobol"))
	if got := domainErr(wrapped); got != http.StatusUnprocessableEntity {
		t.Errorf("domainErr(unsupported language) = %d, want 422", got)
	}
	if got := domainErr(domainmap.ErrFederateNotSupported); got != http.StatusNotImplemented {
		t.Errorf("domainErr(federate) = %d, want 501", got)
	}
}
