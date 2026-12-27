package tipiti

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

var servingAddrRe = regexp.MustCompile(`on (127\.0\.0\.1:\d+)`)

type mountedArchive struct {
	addr       string
	nfs        *nfs3Client
	cmd        *exec.Cmd
	done       chan error
	once       sync.Once
	unmountErr error
}

func (m *mountedArchive) MountPoint() string { return "nfs://" + m.addr }

func (m *mountedArchive) Open(relPath string) (io.ReadCloser, error) {
	if m.nfs == nil {
		return nil, fmt.Errorf("%w: nfs3 client not connected", portability.ErrMountFailed)
	}
	return m.nfs.Open(relPath)
}

// Unmount closes the NFSv3 RPC socket, stops tipiti mount cleanly, and waits for exit.
func (m *mountedArchive) Unmount(ctx context.Context) error {
	m.once.Do(func() {
		m.unmountErr = m.doUnmount(ctx)
	})
	return m.unmountErr
}

func (m *mountedArchive) doUnmount(ctx context.Context) error {
	var errs []error
	if m.nfs != nil {
		_ = m.nfs.Close()
	}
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
	return errors.Join(errs...)
}

// Mount launches tipiti mount --serve-only and attaches a direct loopback NFSv3 RPC client.
func (a *CLIAdapter) Mount(ctx context.Context, archivePath string, opts portability.MountOpts) (portability.MountedArchive, error) {
	bin, err := a.ResolveBinary()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(archivePath); err != nil {
		return nil, fmt.Errorf("%w: archive %s: %v", portability.ErrMountFailed, archivePath, err)
	}
	args := []string{"mount", archivePath, "--serve-only"}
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
		return nil, fmt.Errorf("%w: stdout pipe: %v", portability.ErrMountFailed, err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: start tipiti nfs3 server: %v", portability.ErrMountFailed, err)
	}

	addrCh := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := sc.Text()
			if m := servingAddrRe.FindStringSubmatch(line); len(m) == 2 {
				select {
				case addrCh <- m[1]:
				default:
				}
			}
		}
	}()
	go func() {
		done <- cmd.Wait()
	}()

	ma := &mountedArchive{cmd: cmd, done: done}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = a.mountTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case addr := <-addrCh:
		ma.addr = addr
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
		return nil, fmt.Errorf("%w: timed out after %s waiting for tipiti nfs3 server", portability.ErrMountTimeout, timeout)
	case <-ctx.Done():
		_ = ma.Unmount(context.Background())
		return nil, fmt.Errorf("%w: cancelled while waiting for tipiti nfs3 server: %v", portability.ErrMountFailed, ctx.Err())
	}

	nfs, err := dialNFS3(ma.addr, timeout)
	if err != nil {
		_ = ma.Unmount(context.Background())
		return nil, fmt.Errorf("%w: %v", portability.ErrMountFailed, err)
	}
	ma.nfs = nfs

	rc, err := ma.Open("manifest.json")
	if err != nil {
		_ = ma.Unmount(context.Background())
		return nil, fmt.Errorf("%w: manifest unreadable over nfsv3: %v", portability.ErrMountFailed, err)
	}
	_ = rc.Close()
	return ma, nil
}
