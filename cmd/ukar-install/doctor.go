package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// runDoctor implements ukar-install --doctor (CD-INSTALLER-DOCTOR-HEADLESS-ASSIST):
// detect a prior install, present every recognized breakage signature with
// its surgical fix, and apply one only after explicit confirmation. Falls
// back to a headless Claude Code diagnosis (text-only suggestion) for
// anything the breakage map doesn't recognize.
func runDoctor(cfg installer.Config, r installer.Runner) error {
	in := bufio.NewReader(os.Stdin)

	report := installer.RunDoctorChecks(cfg, r)
	if !report.PriorInstallDetected {
		fmt.Println(i18n.T(i18n.KeyDoctorNoPriorInstall))
		return nil
	}
	if len(report.Findings) == 0 {
		fmt.Println(i18n.T(i18n.KeyDoctorNoFindings))
	} else {
		fmt.Println(i18n.T(i18n.KeyDoctorReinstallHint))
		for i, f := range report.Findings {
			fmt.Println()
			fmt.Printf(i18n.T(i18n.KeyDoctorFindingHeaderTemplate)+"\n", i+1, f.Description)
			fmt.Printf(i18n.T(i18n.KeyDoctorDetailPrefixTemplate)+"\n", f.Detail)

			if f.Fix == nil {
				continue
			}
			if !confirm(in, i18n.T(i18n.KeyDoctorPromptApplyFix)) {
				fmt.Print(i18n.T(i18n.KeyDoctorFixSkipped))
				continue
			}
			msg, err := f.Fix(cfg, r)
			if err != nil {
				fmt.Printf(i18n.T(i18n.KeyDoctorFixErrorTemplate), err)
				continue
			}
			fmt.Printf(i18n.T(i18n.KeyDoctorFixAppliedTemplate), msg)
		}
	}

	fmt.Println()
	if !installer.HeadlessDiagnoseAvailable() {
		return nil
	}
	if !confirm(in, i18n.T(i18n.KeyDoctorHeadlessOfferPrompt)) {
		return nil
	}
	fmt.Print(i18n.T(i18n.KeyDoctorHeadlessLogPathPrompt))
	logPath, _ := in.ReadString('\n')
	logPath = strings.TrimSpace(logPath)

	var logExcerpt string
	if logPath != "" {
		data, err := os.ReadFile(logPath)
		if err != nil {
			fmt.Printf(i18n.T(i18n.KeyDoctorHeadlessLogReadErrTemplate), logPath, err)
		} else {
			logExcerpt = string(data)
		}
	}

	suggestion, err := installer.HeadlessDiagnose(context.Background(), logExcerpt)
	if err != nil {
		fmt.Printf(i18n.T(i18n.KeyDoctorHeadlessErrTemplate), err)
		return nil
	}
	fmt.Print(i18n.T(i18n.KeyDoctorHeadlessResultHeader))
	fmt.Println(suggestion)
	return nil
}

// confirm prints prompt and reads one line from in, treating y/yes/s/sim
// (case-insensitive) as confirmation — y/N covers English, s/N covers
// Portuguese/Spanish, matching whichever the active locale's prompt text
// actually asks for.
func confirm(in *bufio.Reader, prompt string) bool {
	fmt.Print(prompt)
	line, _ := in.ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes" || line == "s" || line == "sim" || line == "si" || line == "sí"
}
