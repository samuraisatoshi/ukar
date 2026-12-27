package tipiti

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

type mountedArchive struct {
	mountPoint string
	cmd        *exec.Cmd
	done       chan error
	once       sync.Once
	unmountErr error
}

func (m *mountedArchive) MountPoint() string { return m.mountPoint }

// Unmount stops tipiti mount gracefully, falls back to OS umount, and removes the empty mountpoint.
func (m *mountedArchive) Unmount(ctx context.Context) error {
	m.once.Do(func() {
		m.unmountErr = m.doUnmount(ctx)
	})
	return m.unmountErr
}

func (m *mountedArchive) doUnmount(ctx context.Context) error {
	var errs []error
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-m.done:
		case <-time.After(5 * time.Second):
			_ = m.cmd.Process.Kill()
			select {
			case <-m.done:
			case <-time.After(2 * time.Second):
			}
		case <-ctx.Done():
			_ = m.cmd.Process.Kill()
			select {
			case <-m.done:
			case <-time.After(2 * time.Second):
			}
		}
	}
	if isMountPoint(m.mountPoint) {
		if err := forceUnmount(ctx, m.mountPoint); err != nil {
			errs = append(errs, fmt.Errorf("fallback unmount %s: %w", m.mountPoint, err))
		}
	}
	if isMountPoint(m.mountPoint) {
		errs = append(errs, fmt.Errorf("mountpoint %s is still mounted; refusing to remove directory", m.mountPoint))
	} else if m.mountPoint != "" {
		if err := os.RemoveAll(m.mountPoint); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove mountpoint %s: %w", m.mountPoint, err))
		}
	}
	return errors.Join(errs...)
}

// Mount starts tipiti mount over loopback NFSv3 and waits until manifest.json is readable.
func (a *CLIAdapter) Mount(ctx context.Context, archivePath string, opts portability.MountOpts) (portability.MountedArchive, error) {
	bin, err := a.ResolveBinary()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(archivePath); err != nil {
		return nil, fmt.Errorf("%w: archive %s: %v", portability.ErrMountFailed, archivePath, err)
	}
	mntDir, err := os.MkdirTemp("", "ukar-tipiti-mnt-*")
	if err != nil {
		return nil, fmt.Errorf("%w: create ephemeral mountpoint: %v", portability.ErrMountFailed, err)
	}
	args := []string{"mount", archivePath, mntDir}
	if id := strings.TrimSpace(opts.Crypto.Identity); id != "" {
		args = append(args, "--identity", id)
	}
	if pf := strings.TrimSpace(opts.Crypto.PassphraseFile); pf != "" {
		args = append(args, "--passphrase-file", pf)
	}
	if bs := strings.TrimSpace(opts.BufferSize); bs != "" {
		args = append(args, "--buffer-size", bs)
	}

	cmd := exec.Command(bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(mntDir)
		return nil, fmt.Errorf("%w: stdout pipe: %v", portability.ErrMountFailed, err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(mntDir)
		return nil, fmt.Errorf("%w: start tipiti mount: %v", portability.ErrMountFailed, err)
	}

	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "mounted ") {
				select {
				case <-ready:
				default:
					close(ready)
				}
			}
		}
	}()
	go func() {
		done <- cmd.Wait()
	}()

	ma := &mountedArchive{mountPoint: mntDir, cmd: cmd, done: done}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = a.mountTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ready:
	case exitErr := <-done:
		ma.cmd = nil
		_ = ma.Unmount(context.Background())
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%w: tipiti exited early: %s", portability.ErrMountFailed, msg)
		}
		return nil, fmt.Errorf("%w: tipiti exited early: %v", portability.ErrMountFailed, exitErr)
	case <-timer.C:
		_ = ma.Unmount(context.Background())
		return nil, fmt.Errorf("%w: timed out after %s waiting for mount readiness", portability.ErrMountTimeout, timeout)
	case <-ctx.Done():
		_ = ma.Unmount(context.Background())
		return nil, fmt.Errorf("%w: cancelled while waiting for mount: %v", portability.ErrMountFailed, ctx.Err())
	}

	// Confirm the mounted VFS actually serves manifest.json over loopback NFSv3.
	manifestPath := filepath.Join(mntDir, "manifest.json")
	if err := waitForFile(ctx, manifestPath, timeout); err != nil {
		_ = ma.Unmount(context.Background())
		return nil, fmt.Errorf("%w: manifest unreadable on mountpoint: %v", portability.ErrMountFailed, err)
	}
	return ma, nil
}

func waitForFile(ctx context.Context, path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("stat %s timed out after %s", path, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func isMountPoint(path string) bool {
	if path == "" {
		return false
	}
	pInfo, err := os.Stat(path)
	if err != nil {
		return false
	}
	parentInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return false
	}
	pStat, ok1 := pInfo.Sys().(*syscall.Stat_t)
	dStat, ok2 := parentInfo.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 {
		return false
	}
	return pStat.Dev != dStat.Dev
}

func forceUnmount(ctx context.Context, path string) error {
	uctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	bin := "umount"
	if runtime.GOOS == "darwin" {
		bin = "/sbin/umount"
	}
	cmd := exec.CommandContext(uctx, bin, path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
