package installer

import (
	"errors"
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

func TestDetectLowResourceHost_CrossPlatformRAMThreshold(t *testing.T) {
	cases := []struct {
		name     string
		goos     string
		goarch   string
		gb       float64
		gpuOut   string
		lspci    bool
		wantFlag bool
	}{
		{"windows 16gb no gpu -> degraded", "windows", "amd64", 16, "Microsoft Basic Display Adapter", false, true},
		{"windows 17gb no gpu -> degraded", "windows", "amd64", 17, "Intel(R) UHD Graphics 620", false, true},
		{"windows 32gb no gpu -> ok", "windows", "amd64", 32, "Microsoft Basic Display Adapter", false, false},
		{"windows 16gb nvidia -> ok", "windows", "amd64", 16, "NVIDIA GeForce RTX 3060", false, false},
		{"linux 17gb intel igpu -> degraded", "linux", "amd64", 17, "00:02.0 VGA compatible controller: Intel UHD Graphics 630", true, true},
		{"linux 17gb nvidia -> ok", "linux", "amd64", 17, "01:00.0 3D controller: NVIDIA Corporation Tesla T4", true, false},
		{"linux 32gb no gpu -> ok", "linux", "amd64", 32, "00:02.0 VGA compatible controller: Intel UHD Graphics 630", true, false},
		{"macos arm64 16gb -> degraded", "darwin", "arm64", 16, "", false, true},
		{"macos arm64 32gb -> ok", "darwin", "arm64", 32, "", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withTotalRAM(t, tc.gb)
			r := &lookMapRunner{
				fakeRunner: fakeRunner{runOut: tc.gpuOut},
				bins:       map[string]bool{"lspci": tc.lspci},
			}
			degraded, reason := detectLowResourceHostForOS(r, tc.goos, tc.goarch)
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
