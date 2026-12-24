package postgres

// nilIfEmpty converts an empty string to nil for nullable TEXT columns.
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
