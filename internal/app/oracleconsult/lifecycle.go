package oracleconsult

import "regexp"

// lifecycleEntityRE matches the kanban entities this wizard treats as
// lifecycle subjects: card, epic, sprint (case-insensitive, whole word).
var lifecycleEntityRE = regexp.MustCompile(`(?i)\b(card|epic|sprint)\b`)

// lifecycleVerbRE matches the lifecycle-transition verbs (PT/EN) that,
// combined with an entity above, mark an intent as being about moving,
// unblocking, or creating a kanban item — rather than a generic "how do I
// use this tool" question. Covers: mover/move/movimentar (move), travad[ao]
// /trava/travando (locked/stuck), bloquead[ao]/bloqueio/desbloquear
// (blocked/unblock), criar/create (create), stuck, avançar/avancar
// (advance), and the literal phrases "next step"/"próximo passo".
var lifecycleVerbRE = regexp.MustCompile(`(?i)\b(mov(?:e|er|imentar|endo)?|trava(?:d[ao]|ndo)?|bloquead[ao]|bloqueio|desbloquear|cri(?:ar|a)|create|stuck|avan(?:ç|c)ar|next[- ]?step|pr[óo]ximo\s+passo)\b`)

// cardOrEpicIDRE extracts the first CD-/EP- style card or epic identifier
// referenced in free text (e.g. "CD-ORACLE-CONSULT-WIZARD", "EP-106").
// Deliberately case-sensitive (uppercase CD-/EP-) — every real card/epic id
// in this codebase is uppercase (see kanban_card-create usage across the
// repo), so a lowercase "cd-" is not treated as an id reference.
var cardOrEpicIDRE = regexp.MustCompile(`\b(?:CD|EP)-[A-Z0-9][A-Z0-9_-]*\b`)

// isLifecycleIntent reports whether intent matches the kanban lifecycle
// pattern documented above: it must mention a lifecycle entity
// (card/epic/sprint) AND a lifecycle verb (mover/travar/criar/...), in any
// order. Either alone is not enough — "card" alone matches many non-lifecycle
// tool questions (e.g. "card criteria"), and "criar" alone is too broad.
func isLifecycleIntent(intent string) bool {
	return lifecycleEntityRE.MatchString(intent) && lifecycleVerbRE.MatchString(intent)
}

// extractCardID returns the first CD-/EP- identifier found in intent, or ""
// when none is present.
func extractCardID(intent string) string {
	return cardOrEpicIDRE.FindString(intent)
}

