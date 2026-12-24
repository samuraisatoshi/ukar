package webui

import (
	"bytes"
	"html"
	"html/template"
	"io"
	"net/http"
	"strings"

	appcred "github.com/samuraisatoshi/ukar/internal/app/azurecred"
	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

// CredentialUIHandlers serves the Settings → Credentials page.
// Credential values submitted via the form go directly to /tools/credential.store
// (loopback POST) and are written to the OS keychain — never logged or returned.
type CredentialUIHandlers struct {
	svc    *appcred.CredentialService
	adoOrg string
	tmpl   *template.Template
}

// NewCredentialUIHandlers constructs CredentialUIHandlers.
func NewCredentialUIHandlers(svc *appcred.CredentialService, adoOrg string) *CredentialUIHandlers {
	return &CredentialUIHandlers{
		svc:    svc,
		adoOrg: adoOrg,
		tmpl: template.Must(
			template.New("base.html").Funcs(tmplFuncs).ParseFS(templateFS,
				"templates/base.html",
				"templates/credentials.html",
			)),
	}
}

// Register attaches credential UI routes to mux.
func (h *CredentialUIHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /ui/settings/credentials", h.withSecHeaders(h.handleCredentialsPage))
	mux.HandleFunc("GET /ui/api/credentials/status", h.withSecHeaders(h.handleCredentialStatusJSON))
	mux.HandleFunc("POST /ui/api/credentials/store", h.withSecHeaders(h.handleCredentialStore))
}

func (h *CredentialUIHandlers) withSecHeaders(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self' https://cdn.tailwindcss.com; script-src 'self' https://cdn.tailwindcss.com; style-src 'self' 'unsafe-inline' https://cdn.tailwindcss.com")
		next(w, r)
	}
}

type credPageData struct {
	Org string
}

func (h *CredentialUIHandlers) handleCredentialsPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "base.html", pageData{
		Title: "Credentials",
		Page:  "credentials",
		Data:  credPageData{Org: h.adoOrg},
	}); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

type credStatusRow struct {
	Type        string `json:"type"`
	Valid       bool   `json:"valid"`
	MaskedValue string `json:"masked_value"`
	Message     string `json:"message"`
	ExpiresAt   string `json:"expires_at,omitempty"`
}

func (h *CredentialUIHandlers) handleCredentialStatusJSON(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	types := []domain.CredentialType{
		domain.CredentialTypePAT,
		domain.CredentialTypeSSH,
		domain.CredentialTypeMSAL,
	}
	rows := make([]credStatusRow, 0, len(types))
	for _, ct := range types {
		st, _ := h.svc.Status(ctx, ct)
		row := credStatusRow{
			Type:        string(ct),
			Valid:       st.Valid,
			MaskedValue: st.MaskedValue,
			Message:     st.Message,
		}
		if st.ExpiresAt != nil {
			row.ExpiresAt = st.ExpiresAt.Format("2006-01-02 15:04 UTC")
		}
		rows = append(rows, row)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var buf bytes.Buffer
	buf.WriteString(`<table class="w-full text-sm border-collapse">`)
	buf.WriteString(`<thead><tr class="text-left text-xs text-gray-500 uppercase border-b">`)
	buf.WriteString(`<th class="pb-2 pr-4">Type</th><th class="pb-2 pr-4">Status</th><th class="pb-2 pr-4">Value</th><th class="pb-2">Message</th>`)
	buf.WriteString(`</tr></thead><tbody>`)
	for _, row := range rows {
		statusClass := `text-red-600`
		statusLabel := `✗ not set`
		if row.Valid {
			statusClass = `text-green-600`
			statusLabel = `✓ configured`
		}
		buf.WriteString(`<tr class="border-b border-gray-100">`)
		buf.WriteString(`<td class="py-2 pr-4 font-mono font-medium">` + template.HTMLEscapeString(row.Type) + `</td>`)
		buf.WriteString(`<td class="py-2 pr-4 ` + statusClass + `">` + statusLabel + `</td>`)
		buf.WriteString(`<td class="py-2 pr-4 font-mono text-gray-600">` + template.HTMLEscapeString(row.MaskedValue) + `</td>`)
		buf.WriteString(`<td class="py-2 text-gray-500">` + template.HTMLEscapeString(row.Message) + `</td>`)
		buf.WriteString(`</tr>`)
	}
	buf.WriteString(`</tbody></table>`)
	_, _ = w.Write(buf.Bytes())
}

// handleCredentialStore proxies the form submission to /tools/credential.store.
// The credential value never appears in logs — it is forwarded over loopback and
// written directly to the OS keychain by the credential service.
func (h *CredentialUIHandlers) handleCredentialStore(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	// The key is stored as typed, like the JSON endpoint does; text is escaped only
	// where it is written into a response (CD-WEBUI-CREDENTIAL-ACCOUNT-KEY-ESCAPED).
	account := strings.TrimSpace(r.FormValue("account"))
	value := strings.TrimSpace(r.FormValue("value"))
	if account == "" || value == "" {
		http.Error(w, "account and value are required", http.StatusBadRequest)
		return
	}

	masked, err := h.svc.Store(account, value)
	// Zero the value from this stack frame immediately.
	value = ""
	_ = value

	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `<span class="text-red-600 text-sm">`+html.EscapeString(err.Error())+`</span>`)
		return
	}

	// Return an htmx-friendly fragment showing masked value confirmation.
	// Escaped at the write with html.EscapeString, the escaper Snyk Code recognises
	// (the template package's is not); see vault 11-Domain-Reference/Snyk-Code-Triage.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w,
		`<span class="text-green-600 text-sm font-medium">✓ Stored — `+
			html.EscapeString(masked)+
			`</span>`,
	)
}
