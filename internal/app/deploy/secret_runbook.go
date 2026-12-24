package depapp

// secret_runbook.go — CD-DEPLOY-PASS-SECRETS-VAULT. Gera os runbooks
// `secrets-seed-<env>` e `secret-rotate-<name>`: o valor viaja por PIPE do
// cofre humano (`pass show`) direto para o Secret Manager
// (`gcloud secrets versions add --data-file=-`).
//
// Invariantes (violação = erro, nunca warning):
//   - o valor NUNCA aparece em argumento, arquivo, log ou audit: `--data-file=-`
//     é a única forma aceita; `--data=` é rejeitado na validação;
//   - todo step é target=local + confirm: quem executa é o humano com o
//     gpg-agent dele — o core não tem (e não pode ter) acesso ao cofre;
//   - o step é interativo (pinentry) e por isso declara timeout > 0 — o
//     invariante no-hang do engine.

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

const (
	// secretStepTimeout dá folga para o humano digitar a passphrase no
	// pinentry sem violar o no-hang do engine.
	secretStepTimeout = 300
	// dataFileStdin é a ÚNICA origem de valor aceita nos steps gerados.
	dataFileStdin = "--data-file=-"
)

// SecretsSeedRunbookID / SecretRotateRunbookID são os ids determinísticos.
func SecretsSeedRunbookID(env deploy.Env) string { return "secrets-seed-" + string(env) }
func SecretRotateRunbookID(name string) string   { return "secret-rotate-" + name }

// SecretsSeedRunbook monta o runbook de seed de TODOS os secrets declarados
// para um env. Create-only no container do secret: uma versão existente nunca
// é sobrescrita por engano — rotação é o outro runbook, explícito.
func SecretsSeedRunbook(workspaceID string, env deploy.Env, project string, sources []deploy.SecretSource) (runbook.Runbook, error) {
	if len(sources) == 0 {
		return runbook.Runbook{}, fmt.Errorf("secrets-seed: nenhuma fonte de secret declarada para o env %s", env)
	}
	if !nameRe.MatchString(project) {
		return runbook.Runbook{}, fmt.Errorf("secrets-seed: project %q fora do charset permitido", project)
	}
	var steps []runbook.Step
	for _, src := range sources {
		if err := src.Validate(); err != nil {
			return runbook.Runbook{}, err
		}
		steps = append(steps,
			secretStep(len(steps), fmt.Sprintf("garante o container do secret %s (create-only)", src.Name),
				ensureSecretCmd(src.Name, project), false),
			secretStep(len(steps)+1, fmt.Sprintf("seed do valor de %s a partir do cofre (%s)", src.Name, src.Path),
				addVersionCmd(src, project), true),
		)
	}
	rb := runbook.Runbook{
		ID:          SecretsSeedRunbookID(env),
		WorkspaceID: workspaceID,
		Title:       fmt.Sprintf("Seed de secrets — %s (%s)", env, project),
		Description: "Seed dos valores de secret a partir do cofre humano (pass+GnuPG) para o Secret Manager. " +
			"Execução HUMANA: cada step roda na máquina do operador, com o gpg-agent dele. O valor nunca passa pelo core.",
		Type:  runbook.TypeWorkspaceReusable,
		Steps: steps,
	}
	return validatedSecretRunbook(rb)
}

// SecretRotateRunbook monta o runbook de rotação de UM secret: nova versão a
// partir do valor atualizado no cofre, seguida da desativação da anterior.
func SecretRotateRunbook(workspaceID string, env deploy.Env, project string, src deploy.SecretSource) (runbook.Runbook, error) {
	if !nameRe.MatchString(project) {
		return runbook.Runbook{}, fmt.Errorf("secret-rotate: project %q fora do charset permitido", project)
	}
	if err := src.Validate(); err != nil {
		return runbook.Runbook{}, err
	}
	steps := []runbook.Step{
		secretStep(0, fmt.Sprintf("nova versão de %s a partir do cofre (%s)", src.Name, src.Path),
			addVersionCmd(src, project), true),
		secretStep(1, fmt.Sprintf("desativa a versão anterior de %s (rollback = enable da versão)", src.Name),
			disablePreviousCmd(src.Name, project), false),
	}
	rb := runbook.Runbook{
		ID:          SecretRotateRunbookID(src.Name),
		WorkspaceID: workspaceID,
		Title:       fmt.Sprintf("Rotação de secret — %s (%s/%s)", src.Name, project, env),
		Description: "Rotação a partir do cofre humano: nova versão via pipe e desativação da anterior. " +
			"Execução HUMANA; o valor nunca passa pelo core.",
		Type:  runbook.TypeWorkspaceReusable,
		Steps: steps,
	}
	return validatedSecretRunbook(rb)
}

// secretStep monta um step do cofre: sempre local + confirm; interativo só
// quando o gpg-agent pode pedir passphrase (aí o timeout é obrigatório).
func secretStep(index int, description, command string, interactive bool) runbook.Step {
	return runbook.Step{
		Index:       index,
		Description: description,
		Command:     command,
		Target:      runbook.TargetLocal,
		Confirm:     true,
		Interactive: interactive,
		TimeoutSec:  secretStepTimeout,
	}
}

func ensureSecretCmd(name, project string) string {
	return fmt.Sprintf("gcloud secrets describe %s --project=%s >/dev/null 2>&1 || gcloud secrets create %s --project=%s --replication-policy=automatic",
		shellQuote(name), shellQuote(project), shellQuote(name), shellQuote(project))
}

func addVersionCmd(src deploy.SecretSource, project string) string {
	return fmt.Sprintf("pass show %s | gcloud secrets versions add %s --project=%s %s",
		shellQuote(src.Path), shellQuote(src.Name), shellQuote(project), dataFileStdin)
}

func disablePreviousCmd(name, project string) string {
	return fmt.Sprintf("prev=$(gcloud secrets versions list %s --project=%s --filter=state:ENABLED --sort-by=~createTime --limit=2 --format='value(name)' | tail -1); "+
		"[ -n \"$prev\" ] && gcloud secrets versions disable \"$prev\" --secret=%s --project=%s",
		shellQuote(name), shellQuote(project), shellQuote(name), shellQuote(project))
}

// validatedSecretRunbook aplica a validação do domínio MAIS o invariante do
// cofre: nenhum step pode carregar valor inline.
func validatedSecretRunbook(rb runbook.Runbook) (runbook.Runbook, error) {
	for _, s := range rb.Steps {
		if strings.Contains(s.Command, "--data=") {
			return runbook.Runbook{}, fmt.Errorf("secret runbook: step %d would use an inline value (--data=). Only %s is accepted", s.Index, dataFileStdin)
		}
	}
	if err := rb.Validate(); err != nil {
		return runbook.Runbook{}, err
	}
	return rb, nil
}
