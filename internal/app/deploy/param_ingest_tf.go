package depapp

// param_ingest_tf.go — CD-DEPLOY-PARAM-REGISTRY-INGEST: leitura do bloco
// locals.parameters de gcp-parameters.tf e promoção das entradas que existem
// SÓ no TF.
//
// A âncora do bloco é `parameters = {` no início de linha: procurar a primeira
// ocorrência textual de "parameters" captura o comentário de cabeçalho e faz a
// própria chave do bloco entrar como se fosse um parâmetro (falso tf-only).

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

var (
	tfParamsAnchorRe = regexp.MustCompile(`(?m)^[ \t]*parameters[ \t]*=[ \t]*\{`)
	tfEntryRe        = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z0-9_]+)[ \t]*=[ \t]*(.+)$`)
	tfFileRe         = regexp.MustCompile(`file\(\s*"([^"]+)"\s*\)`)
	tfStringRe       = regexp.MustCompile(`^"((?:[^"\\]|\\.)*)"$`)
)

// ParseParamsTF extrai o mapa locals.parameters (nome → expressão bruta).
func ParseParamsTF(src string) map[string]string {
	out := map[string]string{}
	loc := tfParamsAnchorRe.FindStringIndex(src)
	if loc == nil {
		return out
	}
	open := strings.LastIndexByte(src[:loc[1]], '{')
	body := readBalancedBlock(src, open)
	for _, m := range tfEntryRe.FindAllStringSubmatch(body, -1) {
		value := strings.TrimSpace(stripTFComment(m[2]))
		if value == "" || value == "{" || value == "[" {
			continue // sub-bloco: a chave não é um parâmetro
		}
		out[m[1]] = value
	}
	return out
}

// readBalancedBlock devolve o conteúdo entre o `{` em openIdx e o `}` que o
// fecha, ignorando chaves dentro de strings (inclusive `${…}` do HCL).
func readBalancedBlock(src string, openIdx int) string {
	if openIdx < 0 || openIdx >= len(src) {
		return ""
	}
	depth, i, start := 0, openIdx, openIdx+1
	for i < len(src) {
		switch {
		case src[i] == '"':
			i = skipString(src, i)
			continue
		case src[i] == '#':
			i = skipLineComment(src, i)
			continue
		case src[i] == '{':
			depth++
		case src[i] == '}':
			depth--
			if depth == 0 {
				return src[start:i]
			}
		}
		i++
	}
	return src[start:]
}

// stripTFComment remove o comentário `#` que não está dentro de string.
func stripTFComment(line string) string {
	for i := 0; i < len(line); {
		switch line[i] {
		case '"':
			i = skipString(line, i)
		case '#':
			return line[:i]
		default:
			i++
		}
	}
	return line
}

// PromoteTFPrompts converte as entradas mo_d_prompt_* do TF (file("…prompt"))
// em ParamEntry prompt-ref: o conteúdo do arquivo NUNCA entra no registry —
// só o path versionado (+hash quando informado). Sem isso os prompts, que só
// existem no TF, ficariam fora do registry e a fonte dupla sobreviveria.
func PromoteTFPrompts(tf map[string]string) []ParamEntry {
	var out []ParamEntry
	for name, expr := range tf {
		if !strings.HasPrefix(name, "mo_d_prompt_") {
			continue
		}
		m := tfFileRe.FindStringSubmatch(expr)
		if m == nil {
			continue
		}
		out = append(out, ParamEntry{
			Name:   strings.ReplaceAll(name, "_", "-"),
			Kind:   ParamPromptRef,
			Path:   promptPath(m[1]),
			Origin: OriginTF,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// promptPath normaliza a referência para o path versionado do workspace dono.
func promptPath(file string) string {
	base := path.Base(file)
	if !strings.HasSuffix(base, ".prompt") {
		base += ".prompt"
	}
	return "deployment/prompts/" + base
}

// tfLiteral devolve o valor quando a expressão TF é uma string literal.
func tfLiteral(expr string) (string, bool) {
	if m := tfStringRe.FindStringSubmatch(expr); m != nil {
		return unescapeTS(m[1]), true
	}
	return "", false
}
