package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/shirou/gopsutil/v4/mem"
)

// lowResourceRAMThresholdGB is the total-RAM ceiling (inclusive) below which
// a host without a dedicated GPU is flagged as a poor fit for running local
// Ollama/Magnitude 20B models (e.g., 16-17 GB RAM CPU-only laptops/servers).
const lowResourceRAMThresholdGB = 24

// appleSiliconLowRAMThresholdGB is the unified-memory threshold for Apple Silicon
// Macs where local 20B models compete directly with OS and editor RAM.
const appleSiliconLowRAMThresholdGB = 16

// totalRAMBytes is a seam over gopsutil so tests can stub RAM without
// depending on the actual host.
var totalRAMBytes = func() (uint64, error) {
	v, err := mem.VirtualMemory()
	if err != nil {
		return 0, err
	}
	return v.Total, nil
}

// integratedGPUNames are substrings of video controller names indicating
// integrated (non-dedicated) graphics. Case-insensitive match.
var integratedGPUNames = []string{
	"microsoft basic display adapter",
	"intel(r) uhd graphics",
	"intel(r) iris",
	"intel(r) hd graphics",
	"intel uhd",
	"intel iris",
	"llvmpipe",
	"virtio",
	"qxl",
	"vmware",
}

// dedicatedGPUNames indicate a real discrete GPU is present.
var dedicatedGPUNames = []string{
	"nvidia", "amd radeon", "radeon rx", "intel(r) arc", "geforce", "quadro", "tesla", "rtx",
}

// DetectLowResourceHost reports whether this host is a poor fit for running
// large local LLM models (Ollama / Magnitude) without offloading to a Harness
// CLI or cloud API provider. Checks Windows, Linux, and macOS.
func DetectLowResourceHost(r Runner) (degraded bool, reason string) {
	return detectLowResourceHostForOS(r, runtime.GOOS, runtime.GOARCH)
}

func detectLowResourceHostForOS(r Runner, goos, goarch string) (degraded bool, reason string) {
	totalBytes, err := totalRAMBytes()
	if err != nil {
		return false, ""
	}
	totalGB := float64(totalBytes) / (1024 * 1024 * 1024)

	switch goos {
	case "windows":
		if totalGB > lowResourceRAMThresholdGB {
			return false, ""
		}
		if hasDedicatedGPU(r) {
			return false, ""
		}
		return true, fmt.Sprintf("Windows, RAM total ~%.0fGB, no dedicated GPU detected", totalGB)

	case "linux":
		if totalGB > lowResourceRAMThresholdGB {
			return false, ""
		}
		if hasDedicatedGPULinux(r) {
			return false, ""
		}
		return true, fmt.Sprintf("Linux, RAM total ~%.0fGB, no dedicated GPU detected", totalGB)

	case "darwin":
		if goarch == "arm64" {
			if totalGB <= appleSiliconLowRAMThresholdGB {
				return true, fmt.Sprintf("macOS arm64, unified RAM ~%.0fGB", totalGB)
			}
			return false, ""
		}
		if totalGB <= lowResourceRAMThresholdGB && !hasDedicatedGPUMacIntel(r) {
			return true, fmt.Sprintf("macOS amd64, RAM total ~%.0fGB, no dedicated GPU detected", totalGB)
		}
		return false, ""

	default:
		return false, ""
	}
}

// hasDedicatedGPU shells out to PowerShell on Windows to list video controllers.
// Any detection failure returns true (fail-safe: do not warn on unknown data).
func hasDedicatedGPU(r Runner) bool {
	out, err := r.Run("powershell", "-NoProfile", "-Command",
		"Get-CimInstance Win32_VideoController | Select-Object -ExpandProperty Name")
	if err != nil || strings.TrimSpace(out) == "" {
		return true
	}
	return classifyGPUList(out)
}

func hasDedicatedGPULinux(r Runner) bool {
	if _, err := os.Stat("/dev/nvidia0"); err == nil {
		return true
	}
	if r != nil && r.LookPath("nvidia-smi") {
		if out, err := r.Run("nvidia-smi", "-L"); err == nil && strings.TrimSpace(out) != "" {
			return true
		}
	}
	if r != nil && r.LookPath("lspci") {
		if out, err := r.Run("lspci"); err == nil && strings.TrimSpace(out) != "" {
			var gpuLines []string
			for _, line := range strings.Split(out, "\n") {
				l := strings.ToLower(line)
				if strings.Contains(l, "vga compatible") || strings.Contains(l, "3d controller") || strings.Contains(l, "display controller") {
					gpuLines = append(gpuLines, line)
				}
			}
			if len(gpuLines) > 0 {
				return classifyGPUList(strings.Join(gpuLines, "\n"))
			}
			return false
		}
	}
	if entries, err := filepath.Glob("/sys/class/drm/card*/device/vendor"); err == nil && len(entries) > 0 {
		for _, p := range entries {
			if b, rerr := os.ReadFile(p); rerr == nil {
				v := strings.ToLower(strings.TrimSpace(string(b)))
				if v == "0x10de" { // NVIDIA
					return true
				}
			}
		}
		return false
	}
	// Fail-safe when no probe tool exists on Linux.
	return true
}

func hasDedicatedGPUMacIntel(r Runner) bool {
	if r == nil {
		return true
	}
	out, err := r.Run("system_profiler", "SPDisplaysDataType")
	if err != nil || strings.TrimSpace(out) == "" {
		return true
	}
	lower := strings.ToLower(out)
	for _, name := range dedicatedGPUNames {
		if strings.Contains(lower, name) {
			return true
		}
	}
	return false
}

func classifyGPUList(out string) bool {
	lower := strings.ToLower(out)
	for _, name := range dedicatedGPUNames {
		if strings.Contains(lower, name) {
			return true
		}
	}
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
