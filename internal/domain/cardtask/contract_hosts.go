package cardtask

import (
	"encoding/json"

	"github.com/samuraisatoshi/ukar/internal/domain/toolname"
)

// plainContract has TaskContract's fields and none of its methods, so encoding
// it inside MarshalJSON does not recurse.
type plainContract TaskContract

// MarshalJSON adds allowed_tools_by_host to every contract answer (decompose,
// get, list, move, dispatch): the stored AllowedTools keep the Claude Code
// spelling and the same list is derived for each host through toolname, so the
// spellings cannot drift. Derived on every encode, never stored.
// Rule doc: docs/oracle-guides/oracle-guide-tool-names-by-host.md.
func (c TaskContract) MarshalJSON() ([]byte, error) {
	view := struct {
		plainContract
		AllowedToolsByHost *toolname.HostSpellings `json:"allowed_tools_by_host,omitempty"`
	}{plainContract: plainContract(c)}
	if len(c.AllowedTools) > 0 {
		spellings := toolname.SpellAll(c.AllowedTools)
		view.AllowedToolsByHost = &spellings
	}
	return json.Marshal(view)
}
