package depapp

// param_ingest_ts.go — CD-DEPLOY-PARAM-REGISTRY-INGEST: scanner determinístico
// de parameter-seeds.ts.
//
// Regex ingênua NÃO serve para o formato real: valores contêm `}` (JSON inline
// {"analytics":false}, URL com {category}/{limit}) e usam as três aspas do TS
// ("/'/`). Um regex non-greedy trunca o valor no primeiro `}` e o classifica
// como expressão não-derivável (falso needs-source) ou — pior — materializa um
// literal truncado no registry. O scanner abaixo respeita strings, comentários
// e balanceamento; mesma entrada, mesma saída (sem I/O, clock ou random).

import (
	"regexp"
	"strings"
)

type tsPair struct{ Name, Expr string }

var (
	tsBucketRe   = regexp.MustCompile(`bucketName\(\s*env\s*,\s*["']([^"']+)["']\s*\)`)
	tsPromptFnRe = regexp.MustCompile("readPrompt\\(\\s*[\"'`]([^\"'`]+)")
	tsInterpRe   = regexp.MustCompile(`\$\{\s*([A-Za-z_][A-Za-z0-9_.]*)\s*\}`)
	tsIdentRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
)

// scanTSSeeds extrai os pares { name: "...", value: <expr> } do arquivo.
func scanTSSeeds(src string) []tsPair {
	var out []tsPair
	for i := 0; i < len(src); {
		ni := findObjectKey(src, i, "name")
		if ni < 0 {
			break
		}
		name, after, ok := readStringLit(src, ni)
		if !ok {
			// "name" que não é chave de seed (ex.: `name: string` da interface)
			i = ni
			continue
		}
		vi := findObjectKey(src, after, "value")
		if vi < 0 {
			break
		}
		expr, end := readValueExpr(src, vi)
		out = append(out, tsPair{Name: name, Expr: strings.TrimSpace(expr)})
		i = end
	}
	return out
}

// findObjectKey devolve o índice logo após o `:` da chave `key`, pulando
// strings e comentários. -1 quando não há mais ocorrências.
func findObjectKey(src string, from int, key string) int {
	for i := from; i < len(src); {
		switch {
		case isQuote(src[i]):
			i = skipString(src, i)
		case strings.HasPrefix(src[i:], "//"):
			i = skipLineComment(src, i)
		case strings.HasPrefix(src[i:], "/*"):
			i = skipBlockComment(src, i)
		case isIdentStart(src[i]):
			j := i
			for j < len(src) && isIdentChar(src[j]) {
				j++
			}
			if src[i:j] == key {
				if k := skipSpace(src, j); k < len(src) && src[k] == ':' {
					return k + 1
				}
			}
			i = j
		default:
			i++
		}
	}
	return -1
}

// readStringLit lê uma string literal ("…", '…' ou `…` sem interpolação) a
// partir de from (pulando espaços) e devolve o conteúdo já desescapado.
func readStringLit(src string, from int) (string, int, bool) {
	i := skipSpace(src, from)
	if i >= len(src) || !isQuote(src[i]) {
		return "", i, false
	}
	end := skipString(src, i)
	raw := src[i:end]
	if len(raw) < 2 {
		return "", end, false
	}
	return unescapeTS(raw[1 : len(raw)-1]), end, true
}

// readValueExpr lê a expressão do valor até a `,` ou `}` que fecha a entrada,
// no nível zero de aninhamento e fora de strings/comentários.
func readValueExpr(src string, from int) (string, int) {
	i := skipSpace(src, from)
	start := i
	depth := 0
	for i < len(src) {
		c := src[i]
		switch {
		case isQuote(c):
			i = skipString(src, i)
			continue
		case strings.HasPrefix(src[i:], "//"):
			// comentário inline encerra o valor quando já há conteúdo
			if depth == 0 {
				return strings.TrimSpace(src[start:i]), skipLineComment(src, i)
			}
			i = skipLineComment(src, i)
			continue
		case strings.HasPrefix(src[i:], "/*"):
			i = skipBlockComment(src, i)
			continue
		case c == '{' || c == '[' || c == '(':
			depth++
		case c == ')' || c == ']':
			depth--
		case c == '}':
			if depth == 0 {
				return strings.TrimSpace(src[start:i]), i + 1
			}
			depth--
		case c == ',':
			if depth == 0 {
				return strings.TrimSpace(src[start:i]), i + 1
			}
		}
		i++
	}
	return strings.TrimSpace(src[start:]), len(src)
}

// skipString devolve o índice logo após a string iniciada em i (i aponta para
// a aspa de abertura). Trata escapes e `${…}` de template literal.
func skipString(src string, i int) int {
	q := src[i]
	i++
	for i < len(src) {
		switch {
		case src[i] == '\\':
			i += 2
			continue
		case q == '`' && strings.HasPrefix(src[i:], "${"):
			i = skipInterp(src, i+2)
			continue
		case src[i] == q:
			return i + 1
		}
		i++
	}
	return len(src)
}

// skipInterp pula o corpo de um ${…} de template literal (pode conter strings).
func skipInterp(src string, i int) int {
	depth := 1
	for i < len(src) {
		switch {
		case isQuote(src[i]):
			i = skipString(src, i)
			continue
		case src[i] == '{':
			depth++
		case src[i] == '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return len(src)
}

func skipLineComment(src string, i int) int {
	for i < len(src) && src[i] != '\n' {
		i++
	}
	return i
}

func skipBlockComment(src string, i int) int {
	if j := strings.Index(src[i+2:], "*/"); j >= 0 {
		return i + 2 + j + 2
	}
	return len(src)
}

func skipSpace(src string, i int) int {
	for i < len(src) {
		switch src[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

func isQuote(c byte) bool      { return c == '"' || c == '\'' || c == '`' }
func isIdentStart(c byte) bool { return c == '_' || c == '$' || isAlpha(c) }
func isIdentChar(c byte) bool  { return isIdentStart(c) || (c >= '0' && c <= '9') }
func isAlpha(c byte) bool      { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func unescapeTS(s string) string {
	return strings.NewReplacer(`\"`, `"`, `\'`, `'`, "\\`", "`", `\\`, `\`, `\n`, "\n", `\t`, "\t").Replace(s)
}

// classifyTS mapeia a expressão do valor para a classe de derivação. A ordem
// importa: prompt (por nome ou readPrompt) → literal → bucket → template →
// url → identificador (needs-source) → expressão livre.
func classifyTS(name, expr string) ParamEntry {
	e := ParamEntry{Name: name, Origin: OriginTS}
	if strings.HasPrefix(name, "mo-d-prompt-") {
		e.Kind = ParamPromptRef
		if m := tsPromptFnRe.FindStringSubmatch(expr); m != nil {
			e.Path = promptPath(m[1])
		}
		return e
	}
	if lit, ok := unquoteTS(expr); ok {
		e.Kind, e.Literal = ParamLiteral, lit
		return e
	}
	if b := tsBucketRe.FindStringSubmatch(expr); b != nil {
		e.Kind, e.Role = ParamBucket, b[1]
		return e
	}
	if tpl, ok := templateBody(expr); ok {
		e.Kind, e.Expr = ParamTemplate, tpl
		return e
	}
	switch expr {
	case "backendBaseUrl":
		e.Kind, e.URLKind = ParamURL, "backend"
	case "clientUrl":
		e.Kind, e.URLKind = ParamURL, "client"
	case "adminApiUrl":
		e.Kind, e.URLKind = ParamURL, "admin"
	default:
		e.Expr = expr
		if tsIdentRe.MatchString(expr) {
			e.Kind = ParamVar
		} else {
			e.Kind = ParamExpr
		}
	}
	return e
}

// unquoteTS reconhece uma string literal COMPLETA nas três aspas do TS. Um
// template literal só é literal quando não interpola.
func unquoteTS(expr string) (string, bool) {
	if len(expr) < 2 || !isQuote(expr[0]) || expr[len(expr)-1] != expr[0] {
		return "", false
	}
	if skipString(expr, 0) != len(expr) {
		return "", false // não é uma única string (ex.: concatenação a + b)
	}
	body := expr[1 : len(expr)-1]
	if expr[0] == '`' && tsInterpRe.MatchString(body) {
		return "", false
	}
	return unescapeTS(body), true
}

// templateBody devolve o corpo de um template literal interpolado — a fórmula
// vira derivation rule (materializada por env/project), nunca needs-source.
func templateBody(expr string) (string, bool) {
	if len(expr) < 2 || expr[0] != '`' || expr[len(expr)-1] != '`' || skipString(expr, 0) != len(expr) {
		return "", false
	}
	body := expr[1 : len(expr)-1]
	if !tsInterpRe.MatchString(body) {
		return "", false
	}
	return body, true
}
