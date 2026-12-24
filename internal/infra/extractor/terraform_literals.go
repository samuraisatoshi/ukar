package extractor

import (
	"regexp"
	"strings"
)

// tfIdentityAttrs are the top-level block attributes that name a cloud resource or its account scope.
// CD-ICG-ENTITY-IDENTITY: the ICG resolver picks one of them by tf_type.
var tfIdentityAttrs = map[string]bool{
	"name": true, "account_id": true, "secret_id": true, "repository_id": true,
	"dataset_id": true, "project_id": true, "project": true, "bucket": true, "topic": true,
}

// tfLiteralAttrRE matches attr = "value" where the value is a plain string literal with no interpolation.
var tfLiteralAttrRE = regexp.MustCompile(`^([a-z_]+)\s*=\s*"([^"$%{}\\]+)"\s*$`)

// tfLiteralAttrs gives the identity attributes at depth 1 of the block that opens at lines[start].
// Each key is tf_attr_<attribute>. A value that is not a plain literal is left out, so it gives no name.
func tfLiteralAttrs(lines []string, start int) map[string]string {
	out := map[string]string{}
	depth := 0
	for i := start; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if i > start && depth == 1 {
			if m := tfLiteralAttrRE.FindStringSubmatch(trimmed); m != nil && tfIdentityAttrs[m[1]] {
				out["tf_attr_"+m[1]] = m[2]
			}
		}
		depth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
		if depth <= 0 {
			break
		}
	}
	return out
}

// tfResourceMeta gives the metadata of a resource block: the old keys plus the literal identity attributes.
func tfResourceMeta(rType string, attrs map[string]string) map[string]string {
	meta := map[string]string{"tf_block": "resource", "tf_type": rType}
	for k, v := range attrs {
		meta[k] = v
	}
	return meta
}
