package deploy

// secret_source.go — CD-DEPLOY-PASS-SECRETS-VAULT. SecretSource declara ONDE
// o valor de um secret vive no cofre humano (pass+GnuPG). O UKAR guarda o
// PATH; o VALOR nunca entra no core, no audit, no log ou no contexto do
// agente — quem lê o valor é o humano, na sua máquina, via gpg-agent.
//
// Par simétrico do parameter registry: parâmetro tem derivation rule, secret
// tem caminho de cofre. Nenhum dos dois guarda segredo no UKAR.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// VaultPass é o único cofre suportado hoje (OCP: outro cofre entra como novo
// valor + renderer próprio, sem tocar no consumidor).
const VaultPass = "pass"

var (
	// secretNameRe: nome de secret do Secret Manager.
	secretNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	// passPathRe: caminho no store, com pelo menos um separador. Charset
	// estrito porque o path é interpolado num comando shell renderizado —
	// espaço, `$`, crase, `;` e `|` não podem existir aqui.
	passPathRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)+$`)
)

// SecretSource é a declaração de fonte de um secret.
type SecretSource struct {
	// Name é o secret no Secret Manager (fonte de RUNTIME).
	Name string `json:"name"`
	// Path é o caminho no cofre humano (fonte de SEED/ROTAÇÃO/DR).
	Path string `json:"path"`
	// Vault identifica o cofre; vazio assume pass.
	Vault string `json:"vault,omitempty"`
}

// NewSecretSource valida e constrói a declaração.
func NewSecretSource(name, path, vault string) (SecretSource, error) {
	s := SecretSource{Name: strings.TrimSpace(name), Path: strings.TrimSpace(path), Vault: strings.TrimSpace(vault)}
	if s.Vault == "" {
		s.Vault = VaultPass
	}
	if err := s.Validate(); err != nil {
		return SecretSource{}, err
	}
	return s, nil
}

// Validate enforça os invariantes da declaração. Um path fora do charset é
// erro fatal, nunca sanitizado em silêncio: sanitizar mudaria o caminho e o
// seed apontaria para outro segredo.
func (s SecretSource) Validate() error {
	if !secretNameRe.MatchString(s.Name) {
		return fmt.Errorf("secret source: name %q is outside the allowed charset ([A-Za-z0-9._-], starting with an alphanumeric)", s.Name)
	}
	if !passPathRe.MatchString(s.Path) {
		return fmt.Errorf("secret source: path %q is invalid. Use <workspace>/<env>/<secret> with [A-Za-z0-9._-]", s.Path)
	}
	if s.Vault != VaultPass {
		return fmt.Errorf("secret source: vault %q is not supported (use %q)", s.Vault, VaultPass)
	}
	return nil
}

// SecretPathFor aplica a convenção canônica <workspace-slug>/<env>/<secret>.
// Determinística: mesma entrada, mesmo caminho — é o que torna o catálogo
// auditável e o DR reproduzível.
func SecretPathFor(workspaceSlug string, env Env, secretName string) string {
	return fmt.Sprintf("%s/%s/%s", slugifyVaultSegment(workspaceSlug), slugifyVaultSegment(string(env)), secretName)
}

// slugifyVaultSegment normaliza um segmento do caminho (minúsculas, separador
// `-`). Só é aplicado a workspace/env — o nome do secret é preservado como
// está e validado, porque ele também identifica o recurso na cloud.
func slugifyVaultSegment(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// SecretRefName extrai o NOME do secret de uma referência "name:version" do
// manifest. Vazio quando a referência não nomeia nada.
func SecretRefName(ref string) string {
	name := ref
	if i := strings.IndexByte(name, ':'); i >= 0 {
		name = name[:i]
	}
	return strings.TrimSpace(name)
}

// ManifestSecretNames devolve, ordenados e sem repetição, os nomes de secret
// referenciados pelo manifest.
func ManifestSecretNames(m Manifest) []string {
	seen := map[string]bool{}
	var out []string
	for _, ev := range m.EnvVars {
		if !ev.Secret {
			continue
		}
		if n := SecretRefName(ev.Value); n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
