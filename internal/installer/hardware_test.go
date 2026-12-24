package installer

import (
	"errors"
	"runtime"
	"testing"
)

func withTotalRAM(t *testing.T, gb float64) {
	t.Helper()
	prev := totalRAMBytes
	totalRAMBytes = func() (uint64, error) {
		return uint64(gb * 1024 * 1024 * 1024), nil
	}
	t.Cleanup(func() { totalRAMBytes = prev })
}

func TestDetectLowResourceHost_NonWindowsNeverDegraded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("this test asserts non-Windows behavior")
	}
	withTotalRAM(t, 8)
	degraded, _ := DetectLowResourceHost(&fakeRunner{})
	if degraded {
		t.Fatal("non-Windows host must never be flagged, regardless of RAM/GPU")
	}
}

func TestDetectLowResourceHost_RAMThreshold(t *testing.T) {
	cases := []struct {
		name     string
		gb       float64
		gpuOut   string
		wantFlag bool
	}{
		{"16gb no dedicated gpu -> degraded", 16, "Microsoft Basic Display Adapter", true},
		{"8gb no dedicated gpu -> degraded", 8, "Intel(R) UHD Graphics 620", true},
		{"32gb no dedicated gpu -> not degraded (enough RAM)", 32, "Microsoft Basic Display Adapter", false},
		{"16gb with NVIDIA -> not degraded (has GPU)", 16, "NVIDIA GeForce RTX 3060", false},
		{"16gb with AMD Radeon -> not degraded", 16, "AMD Radeon RX 6600", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withTotalRAM(t, tc.gb)
			r := &fakeRunner{runOut: tc.gpuOut}
			degraded, reason := detectLowResourceHostForOS(r, "windows")
			if degraded != tc.wantFlag {
				t.Fatalf("degraded = %v, want %v (reason=%q)", degraded, tc.wantFlag, reason)
			}
		})
	}
}

func TestHasDedicatedGPU_ShellFailureFailsSafe(t *testing.T) {
	r := &fakeRunner{runErr: errors.New("powershell not found")}
	if !hasDedicatedGPU(r) {
		t.Fatal("a failed GPU detection must assume a GPU is present (fail-safe: never warn on uncertain data)")
	}
}

func TestHasDedicatedGPU_EmptyOutputFailsSafe(t *testing.T) {
	r := &fakeRunner{runOut: "   \n  "}
	if !hasDedicatedGPU(r) {
		t.Fatal("empty GPU listing must assume a GPU is present")
	}
}

func TestHasDedicatedGPU_UnknownNameAssumesPresent(t *testing.T) {
	// A GPU string that is neither in the integrated nor dedicated lists must
	// never trigger the warning — only explicit integrated-only matches do.
	r := &fakeRunner{runOut: "Some Future GPU Vendor XYZ 9000"}
	if !hasDedicatedGPU(r) {
		t.Fatal("unrecognized GPU name must be treated as a GPU being present")
	}
}

func TestHasDedicatedGPU_IntegratedOnlyReturnsFalse(t *testing.T) {
	r := &fakeRunner{runOut: "Intel(R) UHD Graphics 630"}
	if hasDedicatedGPU(r) {
		t.Fatal("integrated-only GPU listing must report no dedicated GPU")
	}
}
