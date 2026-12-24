package wshttp

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
)

// noteReceipt answers context.note-add with the new note id only, never its content
// (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).
func noteReceipt(_ *http.Request, _, full []byte) (shape.Receipt, error) {
	var n struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(full, &n); err != nil {
		return shape.Receipt{}, fmt.Errorf("decode note-add answer: %w", err)
	}
	return shape.Receipt{OK: true, ID: n.ID}, nil
}
