package icg

import "time"

// Template is a Go text/template body associated with an entity_type.
// Stored in icg_templates; used by ICGCodegen to generate .tf resources.
type Template struct {
	EntityType   string    `json:"entity_type"`
	TemplateBody string    `json:"template_body"`
	Description  string    `json:"description"`
	UpdatedAt    time.Time `json:"updated_at"`
}
