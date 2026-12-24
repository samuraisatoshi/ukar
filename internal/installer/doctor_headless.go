package installer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// HeadlessDiagnoseAvailable reports whether the `claude` CLI is on PATH —
// callers should check this before offering the headless-fallback path at
// all, since claudecli.New() panics otherwise.
func HeadlessDiagnoseAvailable() bool {
	return claudecli.Available()
}

// HeadlessDiagnose asks the `claude` CLI, in headless one-shot mode, to
// diagnose an install failure that didn't match any known breakage
// signature (CD-INSTALLER-DOCTOR-HEADLESS-ASSIST). claudecli.ClaudeCLIInference
// is a plain text completion with no tool access — this returns a
// suggestion as text and never executes anything; the caller decides
// whether and how to act on what comes back.
func HeadlessDiagnose(ctx context.Context, logExcerpt string) (string, error) {
	if !HeadlessDiagnoseAvailable() {
		return "", errors.New(i18n.T(i18n.KeyHeadlessUnavailableErr))
	}

	prompt := fmt.Sprintf(i18n.T(i18n.KeyHeadlessPromptIntroTemplate),
		strings.TrimSpace(logExcerpt), readEnvSnapshotForDiagnosis())
	// The LLM has no way to know the installer's active locale on its own —
	// tell it explicitly so the suggestion it hands back is in the language
	// the person running the installer actually asked for (i18n.SetLocale,
	// cmd/ukar-install/main.go), not whatever language the prompt happens to
	// be written in.
	prompt += "\n\n" + i18n.T(i18n.KeyHeadlessResponseLanguageInstruction)

	c := claudecli.New()
	return c.Complete(ctx, inference.CompletionRequest{Prompt: prompt})
}

// readEnvSnapshotForDiagnosis returns ~/.ukar/env with any credential-shaped
// value masked — this snapshot is sent to an LLM, so it must never leak a
// real password even though the local default (postgres://ukar:ukar@...) is
// not actually sensitive.
func readEnvSnapshotForDiagnosis() string {
	path, err := ukarEnvFilePath()
	if err != nil {
		return i18n.T(i18n.KeyHeadlessEnvUnavailable)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return i18n.T(i18n.KeyHeadlessEnvUnavailable)
	}
	return maskCredentialsInEnvSnapshot(string(data))
}

// dsnCredentialsPattern matches the userinfo segment of a DSN/URL
// (scheme://user:password@...) so it can be replaced with a masked form
// without touching the rest of the line.
var dsnCredentialsPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^:/@\s]+):([^@/\s]+)@`)

func maskCredentialsInEnvSnapshot(content string) string {
	return dsnCredentialsPattern.ReplaceAllString(content, "${1}${2}:***@")
}
