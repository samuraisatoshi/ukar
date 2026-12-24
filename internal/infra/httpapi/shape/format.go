// Package shape holds the wire contract v1 for tool results: the format
// parameter (receipt | brief | full), the Receipt type and list paging.
package shape

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Format is the result shape a caller asks for.
type Format string

const (
	// FormatReceipt is the short mutation answer: ok, id, status, rev (no echo).
	FormatReceipt Format = "receipt"
	// FormatBrief is the short projection of a read.
	FormatBrief Format = "brief"
	// FormatFull is today's output; it is the HTTP default.
	FormatFull Format = "full"
)

// ErrUnknownFormat is the sentinel for a format value outside the contract.
// Behavior change: an unknown format now gives 400 where routes ignored it before.
var ErrUnknownFormat = errors.New("unknown format")

// maxEchoedFormat limits how much of a bad format value an error shows.
const maxEchoedFormat = 32

// FromString maps a raw value to a Format; empty means FormatFull. legacy lists
// the route's own older values, returned as-is (e.g. card-get "text").
func FromString(raw string, legacy ...string) (Format, error) {
	switch Format(raw) {
	case "", FormatFull:
		return FormatFull, nil
	case FormatReceipt:
		return FormatReceipt, nil
	case FormatBrief:
		return FormatBrief, nil
	}
	for _, l := range legacy {
		if raw == l {
			return Format(raw), nil
		}
	}
	return "", fmt.Errorf("format %q: %w (use receipt, brief or full)", CutText(raw, maxEchoedFormat), ErrUnknownFormat)
}

// Resolve picks the body value first, then the ?format= query parameter.
func Resolve(r *http.Request, bodyValue string, legacy ...string) (Format, error) {
	if bodyValue != "" {
		return FromString(bodyValue, legacy...)
	}
	return FromString(r.URL.Query().Get("format"), legacy...)
}

// ParseFormat reads the format field of a raw JSON body, else the query.
// A body that is not a JSON object is left to the handler to reject.
func ParseFormat(r *http.Request, body []byte) (Format, error) {
	var probe struct {
		Format json.RawMessage `json:"format"`
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(trimmed, &probe) != nil || len(probe.Format) == 0 {
		return Resolve(r, "")
	}
	if string(probe.Format) == "null" {
		return Resolve(r, "")
	}
	var value string
	if err := json.Unmarshal(probe.Format, &value); err != nil {
		return "", fmt.Errorf("format must be a string: %w", ErrUnknownFormat)
	}
	return Resolve(r, value)
}
