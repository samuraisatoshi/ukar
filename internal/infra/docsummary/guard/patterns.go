package guard

import "regexp"

// maskedText replaces every secret value. Go regexp has no backtracking, so every pattern runs in linear time.
const maskedText = "[MASKED]"

// secretKeys are the key names whose value is a secret. A key may have a prefix, for example access_token.
const secretKeys = `(?:password|passwd|secret|secret[_-]?(?:access[_-]?)?key|token|api[_-]?key|authorization|client[_-]?secret|private[_-]?key)`

// keyAndSeparator matches a key, its closing quote and the separator. The spaces stay on one line.
const keyAndSeparator = `(?i)(` + secretKeys + `["']?[ \t]*(?::=|[:=])[ \t]*`

// Block patterns run on the whole text. They start with a fixed text, so the scan of a clean text is fast.
var (
	// pemBegin is the first line of a PEM private key block.
	pemBegin = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----`)
	// pemEnd is the last line of a PEM private key block.
	pemEnd = regexp.MustCompile(`-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----`)
	// jwtToken is a JSON web token: three base64url parts, the first one starts with eyJ.
	jwtToken = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
)

// Line patterns run on one line at a time. No pattern crosses a line end.
var (
	// awsAccessKeyID is an AWS access key id: AKIA or ASIA and 16 upper case letters or digits.
	awsAccessKeyID = regexp.MustCompile(`(?:AKIA|ASIA)[A-Z0-9]{16}`)
	// bearerToken is a Bearer token. Group 1 is the word Bearer and the spaces, and it stays.
	bearerToken = regexp.MustCompile(`(?i)(\bbearer[ \t]+)[A-Za-z0-9._~+/=-]+`)
	// doubleQuotedValue is a key with a double quoted value. A missing closing quote masks to the line end.
	// Group 1 is the key and the separator, and it stays.
	doubleQuotedValue = regexp.MustCompile(keyAndSeparator + `)"[^"\r\n]*"?`)
	// singleQuotedValue is a key with a single quoted value. A missing closing quote masks to the line end.
	// Group 1 is the key and the separator, and it stays.
	singleQuotedValue = regexp.MustCompile(keyAndSeparator + `)'[^'\r\n]*'?`)
	// plainValue is a key with an unquoted value. Group 1 keeps the key, the separator and an auth scheme word.
	plainValue = regexp.MustCompile(keyAndSeparator + `(?:(?:bearer|basic|digest|negotiate)[ \t]+)?)[^\s"'&=][^\s"'&]*`)
)

// keyHints are lower case. A line with none of them holds no key that a key and value pattern can find.
var keyHints = []string{
	"password", "passwd", "secret", "token", "authorization",
	"api_key", "api-key", "apikey", "private_key", "private-key", "privatekey",
}

// lineHints are the hints of all line patterns. A line with none of them stays as it is.
var lineHints = append([]string{"bearer", "akia", "asia"}, keyHints...)

// maskRule is one line pattern, its replacement template and the checks that skip it.
// The line must hold one of the hints (lower case) and the quote text (raw). An empty check passes.
type maskRule struct {
	re    *regexp.Regexp
	repl  string
	hints []string
	quote string
}

// lineRules is the order of the line passes. A key and value pair goes last.
var lineRules = []maskRule{
	{re: awsAccessKeyID, repl: maskedText, hints: []string{"akia", "asia"}},
	{re: bearerToken, repl: "${1}" + maskedText, hints: []string{"bearer"}},
	{re: doubleQuotedValue, repl: "${1}\"" + maskedText + "\"", hints: keyHints, quote: `"`},
	{re: singleQuotedValue, repl: "${1}'" + maskedText + "'", hints: keyHints, quote: `'`},
	{re: plainValue, repl: "${1}" + maskedText, hints: keyHints},
}
