// Package main — service subcommand for ukar-core.
// Registers ukar-core as an OS user-level daemon:
//   macOS  → ~/Library/LaunchAgents/dev.ukar.core.plist (launchctl)
//   Linux  → ~/.config/systemd/user/ukar-core.service (systemctl --user)
//   Windows → Task Scheduler (schtasks)
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"
)

const (
	launchAgentLabel = "dev.ukar.core"
	systemdUnit      = "ukar-core"
	taskName         = "ukar-core"
)

// serviceUsage prints available subcommands.
func serviceUsage() {
	fmt.Fprintln(os.Stderr, "usage: ukar-core service <install|uninstall|start|stop|status|logs>")
}

// runService dispatches `ukar-core service <cmd>` and returns an OS exit code.
func runService(args []string) int {
	if len(args) == 0 {
		serviceUsage()
		return 1
	}
	switch args[0] {
	case "install":
		return serviceInstall()
	case "uninstall":
		return serviceUninstall()
	case "start":
		return serviceStart()
	case "stop":
		return serviceStop()
	case "status":
		return serviceStatus()
	case "logs":
		return serviceLogs()
	default:
		fmt.Fprintf(os.Stderr, "unknown service command %q\n", args[0])
		serviceUsage()
		return 1
	}
}

// ── macOS LaunchAgent ────────────────────────────────────────────────────────

const launchAgentPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>             <string>dev.ukar.core</string>
  <key>ProgramArguments</key>  <array><string>{{.BinPath}}</string></array>
  <key>RunAtLoad</key>         <true/>
  <key>KeepAlive</key>         <true/>
  <key>StandardOutPath</key>   <string>{{.LogPath}}</string>
  <key>StandardErrorPath</key> <string>{{.LogPath}}</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>UKAR_PG_DSN</key> <string>{{.PgDSN}}</string>
    <key>PATH</key>       <string>/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
  </dict>
</dict>
</plist>
`

// ── Linux systemd user unit ──────────────────────────────────────────────────

const systemdUnitFile = `[Unit]
Description=UKAR Core server
After=network.target

[Service]
ExecStart={{.BinPath}}
Restart=on-failure
StandardOutput=append:{{.LogPath}}
StandardError=append:{{.LogPath}}
Environment=UKAR_PG_DSN={{.PgDSN}}

[Install]
WantedBy=default.target
`

// ── shared helpers ───────────────────────────────────────────────────────────

type serviceParams struct {
	BinPath string
	LogPath string
	PgDSN   string
}

func resolveParams() (serviceParams, error) {
	bin, err := os.Executable()
	if err != nil {
		return serviceParams{}, fmt.Errorf("cannot resolve binary path: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return serviceParams{}, fmt.Errorf("cannot determine home directory: %w", err)
	}
	logPath := filepath.Join(home, ".ukar", "ukar-core.log")
	cfg, _ := loadGlobalConfig()
	return serviceParams{BinPath: bin, LogPath: logPath, PgDSN: cfg.PostgresDSN}, nil
}

func launchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist"), nil
}

func systemdUnitPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "systemd", "user", systemdUnit+".service"), nil
}

func runCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ── install ──────────────────────────────────────────────────────────────────

func serviceInstall() int {
	params, err := resolveParams()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		return 1
	}
	switch runtime.GOOS {
	case "darwin":
		return installLaunchAgent(params)
	case "linux":
		return installSystemd(params)
	case "windows":
		return installWindowsTask(params)
	default:
		fmt.Fprintf(os.Stderr, "fatal: unsupported OS %q\n", runtime.GOOS)
		return 1
	}
}

func installLaunchAgent(p serviceParams) int {
	path, err := launchAgentPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: mkdir: %v\n", err)
		return 1
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: create plist: %v\n", err)
		return 1
	}
	defer f.Close()
	t := template.Must(template.New("plist").Parse(launchAgentPlist))
	if err := t.Execute(f, p); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: render plist: %v\n", err)
		return 1
	}
	if err := runCmd("launchctl", "load", "-w", path); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: launchctl load: %v\n", err)
		return 1
	}
	fmt.Printf("Service installed and loaded: %s\n", path)
	return 0
}

func installSystemd(p serviceParams) int {
	path, err := systemdUnitPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: mkdir: %v\n", err)
		return 1
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: create unit: %v\n", err)
		return 1
	}
	defer f.Close()
	t := template.Must(template.New("unit").Parse(systemdUnitFile))
	if err := t.Execute(f, p); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: render unit: %v\n", err)
		return 1
	}
	_ = runCmd("systemctl", "--user", "daemon-reload")
	if err := runCmd("systemctl", "--user", "enable", "--now", systemdUnit); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: systemctl enable: %v\n", err)
		return 1
	}
	fmt.Printf("Service installed and enabled: %s\n", path)
	return 0
}

func installWindowsTask(p serviceParams) int {
	args := []string{
		"/create", "/f",
		"/tn", taskName,
		"/tr", p.BinPath,
		"/sc", "ONLOGON",
		"/ru", os.Getenv("USERNAME"),
	}
	if err := runCmd("schtasks", args...); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: schtasks create: %v\n", err)
		return 1
	}
	fmt.Printf("Task Scheduler entry created: %s\n", taskName)
	return 0
}

// ── uninstall ────────────────────────────────────────────────────────────────

func serviceUninstall() int {
	switch runtime.GOOS {
	case "darwin":
		path, err := launchAgentPath()
		if err != nil {
			fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
			return 1
		}
		_ = runCmd("launchctl", "unload", "-w", path)
		_ = os.Remove(path)
		fmt.Println("LaunchAgent removed.")
	case "linux":
		_ = runCmd("systemctl", "--user", "disable", "--now", systemdUnit)
		path, _ := systemdUnitPath()
		_ = os.Remove(path)
		_ = runCmd("systemctl", "--user", "daemon-reload")
		fmt.Println("systemd unit removed.")
	case "windows":
		_ = runCmd("schtasks", "/delete", "/tn", taskName, "/f")
		fmt.Println("Task Scheduler entry removed.")
	default:
		fmt.Fprintf(os.Stderr, "fatal: unsupported OS %q\n", runtime.GOOS)
		return 1
	}
	return 0
}

// ── start / stop ─────────────────────────────────────────────────────────────

func serviceStart() int {
	var err error
	switch runtime.GOOS {
	case "darwin":
		err = runCmd("launchctl", "start", launchAgentLabel)
	case "linux":
		err = runCmd("systemctl", "--user", "start", systemdUnit)
	case "windows":
		err = runCmd("schtasks", "/run", "/tn", taskName)
	default:
		fmt.Fprintf(os.Stderr, "fatal: unsupported OS %q\n", runtime.GOOS)
		return 1
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: start: %v\n", err)
		return 1
	}
	fmt.Println("Service started.")
	return 0
}

func serviceStop() int {
	var err error
	switch runtime.GOOS {
	case "darwin":
		err = runCmd("launchctl", "stop", launchAgentLabel)
	case "linux":
		err = runCmd("systemctl", "--user", "stop", systemdUnit)
	case "windows":
		err = runCmd("schtasks", "/end", "/tn", taskName)
	default:
		fmt.Fprintf(os.Stderr, "fatal: unsupported OS %q\n", runtime.GOOS)
		return 1
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: stop: %v\n", err)
		return 1
	}
	fmt.Println("Service stopped.")
	return 0
}

// ── status ───────────────────────────────────────────────────────────────────

func serviceStatus() int {
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command("launchctl", "list", launchAgentLabel).Output()
		if err != nil {
			fmt.Println("Service: not running")
			return 0
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.TrimSpace(line) != "" {
				fmt.Println(line)
			}
		}
	case "linux":
		return runCmdPassthrough("systemctl", "--user", "status", systemdUnit)
	case "windows":
		return runCmdPassthrough("schtasks", "/query", "/tn", taskName, "/fo", "list")
	default:
		fmt.Fprintf(os.Stderr, "fatal: unsupported OS %q\n", runtime.GOOS)
		return 1
	}
	return 0
}

// ── logs ─────────────────────────────────────────────────────────────────────

func serviceLogs() int {
	switch runtime.GOOS {
	case "darwin", "windows":
		home, _ := os.UserHomeDir()
		logPath := filepath.Join(home, ".ukar", "ukar-core.log")
		return runCmdPassthrough("tail", "-f", logPath)
	case "linux":
		return runCmdPassthrough("journalctl", "--user", "-u", systemdUnit, "-f")
	default:
		fmt.Fprintf(os.Stderr, "fatal: unsupported OS %q\n", runtime.GOOS)
		return 1
	}
}

// runCmdPassthrough runs a command with inherited stdio and returns its exit code.
func runCmdPassthrough(name string, args ...string) int {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

