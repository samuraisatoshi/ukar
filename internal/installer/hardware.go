package installer

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/shirou/gopsutil/v4/mem"
)

// lowResourceRAMThresholdGB is the total-RAM ceiling (inclusive) below which
// a Windows host without a dedicated GPU is flagged as a poor fit for running
// gpt-oss:20b locally via Ollama — reported cause of system freezes/thrash on
// 16GB laptops (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
const lowResourceRAMThresholdGB = 16

// totalRAMBytes is a seam over gopsutil so tests can stub RAM without
// depending on the actual host.
var totalRAMBytes = func() (uint64, error) {
	v, err := mem.VirtualMemory()
	if err != nil {
		return 0, err
	}
	return v.Total, nil
}

// integratedGPUNames are substrings of Win32_VideoController names that
// indicate integrated (non-dedicated) graphics. Case-insensitive match.
var integratedGPUNames = []string{
	"microsoft basic display adapter",
	"intel(r) uhd graphics",
	"intel(r) iris",
	"intel(r) hd graphics",
}

// dedicatedGPUNames are substrings that indicate a real, dedicated GPU is
// present — checked first since a host can report both an integrated chip
// (Intel UHD) and a dedicated one (NVIDIA) in the same Win32_VideoController
// listing.
var dedicatedGPUNames = []string{
	"nvidia", "amd radeon", "radeon rx", "intel(r) arc",
}

// DetectLowResourceHost reports whether this host is a poor fit for running
// gpt-oss:20b locally via Ollama: Windows, <=16GB total RAM, no dedicated GPU
// detected. Detection failures (RAM read error, GPU shell-out error/empty
// output) are treated as "not degraded" — a missed warning is far cheaper
// than a wrong one, and this must never block or fail the install.
func DetectLowResourceHost(r Runner) (degraded bool, reason string) {
	return detectLowResourceHostForOS(r, runtime.GOOS)
}

// detectLowResourceHostForOS is DetectLowResourceHost parameterized by GOOS,
// so tests can exercise the Windows-specific logic on any host.
func detectLowResourceHostForOS(r Runner, goos string) (degraded bool, reason string) {
	if goos != "windows" {
		return false, ""
	}

	totalBytes, err := totalRAMBytes()
	if err != nil {
		return false, ""
	}
	totalGB := float64(totalBytes) / (1024 * 1024 * 1024)
	if totalGB > lowResourceRAMThresholdGB {
		return false, ""
	}

	if hasDedicatedGPU(r) {
		return false, ""
	}

	return true, fmt.Sprintf("Windows, RAM total ~%.0fGB, sem GPU dedicada detectada", totalGB)
}

// hasDedicatedGPU shells out to PowerShell to list video controllers. Any
// detection failure (command error, empty output) returns true (assume a GPU
// is present) — the fail-safe direction here is "don't warn", matching
// DetectLowResourceHost's own fail-safe contract.
func hasDedicatedGPU(r Runner) bool {
	out, err := r.Run("powershell", "-NoProfile", "-Command",
		"Get-CimInstance Win32_VideoController | Select-Object -ExpandProperty Name")
	if err != nil || strings.TrimSpace(out) == "" {
		return true
	}
	lower := strings.ToLower(out)
	for _, name := range dedicatedGPUNames {
		if strings.Contains(lower, name) {
			return true
		}
	}
	// Every reported controller is a known-integrated name -> no dedicated GPU.
	// An unrecognized name (neither integrated nor dedicated list) is treated
	// as "has a GPU" — only explicit integrated-only matches trigger the
	// warning, never an unfamiliar GPU string.
	for _, line := range strings.Split(out, "\n") {
		line = strings.ToLower(strings.TrimSpace(line))
		if line == "" {
			continue
		}
		known := false
		for _, name := range integratedGPUNames {
			if strings.Contains(line, name) {
				known = true
				break
			}
		}
		if !known {
			return true
		}
	}
	return false
}
