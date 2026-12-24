package icgapp

// AttributeSpec is one known attribute for a type_id, with a friendly label
// for the sidebar (CD-ICG-TYPED-SCHEMA) instead of the raw Metadata key.
type AttributeSpec struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// AttributeSchemaEntry is the attribute catalog for one type_id.
// AllowUnknown controls whether Metadata keys absent from Specs still render
// as a fallback (true for everything except "secret" — CD-ICG-TYPED-SCHEMA
// criterion 3: secrets only ever surface an explicit allowlist, defense in
// depth alongside ValidateNoCredentialShapedValues at write time).
type AttributeSchemaEntry struct {
	Specs        []AttributeSpec `json:"specs"`
	AllowUnknown bool            `json:"allow_unknown"`
}

// attributeSchemas is the catalog seeded for the type_ids observed in real
// acme-api data (250 entities, env prod) plus the fields CD-ICG-LIVE-STATUS-
// COLLECT already writes into service entities' Metadata at top level
// (project/region set at discover/import time).
var attributeSchemas = map[string]AttributeSchemaEntry{
	"service": {
		AllowUnknown: true,
		Specs: []AttributeSpec{
			{Key: "region", Label: "Região"},
			{Key: "project", Label: "Projeto GCP"},
			{Key: "image", Label: "Imagem do container"},
			{Key: "cpu", Label: "CPU"},
			{Key: "memory", Label: "Memória"},
			{Key: "min_instances", Label: "Instâncias mínimas"},
			{Key: "max_instances", Label: "Instâncias máximas"},
			{Key: "ingress", Label: "Ingress"},
			{Key: "service_account", Label: "Service Account"},
			{Key: "url", Label: "URL"},
			{Key: "latest_ready_revision", Label: "Revision ativa"},
		},
	},
	"api_service": {
		AllowUnknown: true,
		Specs: []AttributeSpec{
			{Key: "project", Label: "Projeto GCP"},
			{Key: "tf_label", Label: "Label Terraform"},
			{Key: "reason", Label: "Motivo"},
			{Key: "source", Label: "Origem"},
		},
	},
	"config_param": {
		AllowUnknown: true,
		Specs: []AttributeSpec{
			{Key: "project", Label: "Projeto GCP"},
			{Key: "tf_label", Label: "Label Terraform"},
		},
	},
	"secret": {
		AllowUnknown: false, // allowlist estrita — nunca mostra chave fora daqui
		Specs: []AttributeSpec{
			{Key: "rotation_policy", Label: "Política de rotação"},
			{Key: "last_rotated", Label: "Última rotação"},
			{Key: "secret_id", Label: "ID do secret"},
			{Key: "created_at", Label: "Criado em"},
		},
	},
}

// AttributeSchema returns the catalog entry for typeID. Unknown type_ids
// (including ones registered dynamically via icg.type-register) fall back to
// an empty catalog with AllowUnknown=true — today's behaviour preserved,
// never hides information for a type not yet cataloged.
func AttributeSchema(typeID string) AttributeSchemaEntry {
	if entry, ok := attributeSchemas[typeID]; ok {
		return entry
	}
	return AttributeSchemaEntry{AllowUnknown: true}
}

