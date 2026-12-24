package pty

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/google/uuid"
	domain "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

const (
	asyncLogDir  = "/tmp"
	jobTTL       = 24 * time.Hour
	defaultLimit = 50
	killGrace    = 5 * time.Second
	tailLines    = 200
)

// AsyncBashService runs bash commands as background jobs persisted in Postgres.
type AsyncBashService struct {
	repo domain.AsyncBashJobRepo
}

func NewAsyncBashService(repo domain.AsyncBashJobRepo) *AsyncBashService {
	return &AsyncBashService{repo: repo}
}

// Submit enqueues a new job and returns its ID immediately (<100ms).
func (s *AsyncBashService) Submit(workspaceID, command, env, workdir string) (string, error) {
	jobID := uuid.New().String()
	logPath := fmt.Sprintf("%s/ukar-async-%s.log", asyncLogDir, jobID)
	now := time.Now()
	job := domain.AsyncBashJob{
		JobID:       jobID,
		WorkspaceID: workspaceID,
		Command:     command,
		Env:         env,
		Workdir:     workdir,
		Status:      domain.AsyncJobStatusPending,
		LogPath:     logPath,
		StartedAt:   now,
		ExpiresAt:   now.Add(jobTTL),
	}
	if err := s.repo.Save(job); err != nil {
		return "", fmt.Errorf("async bash: save job: %w", err)
	}
	go s.run(jobID, command, env, workdir, logPath)
	return jobID, nil
}

func (s *AsyncBashService) run(jobID, command, env, workdir, logPath string) {
	cmd := exec.Command("bash", "-c", command)
	if workdir != "" {
		cmd.Dir = workdir
	}
	if env != "" {
		cmd.Env = append(os.Environ(), env)
	}
	f, err := os.Create(logPath)
	if err != nil {
		s.fail(jobID, -1)
		return
	}
	defer f.Close()
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Start(); err != nil {
		s.fail(jobID, -1)
		return
	}
	_ = s.repo.UpdatePID(jobID, cmd.Process.Pid)
	_ = s.repo.UpdateStatus(jobID, domain.AsyncJobStatusRunning, nil, nil)
	err = cmd.Wait()
	now := time.Now()
	exitCode := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			exitCode = exit.ExitCode()
		} else {
			exitCode = -1
		}
	}
	status := domain.AsyncJobStatusDone
	if exitCode != 0 {
		status = domain.AsyncJobStatusFailed
	}
	_ = s.repo.UpdateStatus(jobID, status, &exitCode, &now)
}

func (s *AsyncBashService) fail(jobID string, code int) {
	now := time.Now()
	_ = s.repo.UpdateStatus(jobID, domain.AsyncJobStatusFailed, &code, &now)
}

// Status returns the current state of a job.
func (s *AsyncBashService) Status(jobID string) (domain.AsyncBashJob, error) {
	return s.repo.FindByID(jobID)
}

// Output returns the last N lines of the job log.
func (s *AsyncBashService) Output(jobID string, lines int) ([]string, bool, error) {
	job, err := s.repo.FindByID(jobID)
	if err != nil {
		return nil, false, err
	}
	if lines <= 0 {
		lines = tailLines
	}
	f, err := os.Open(job.LogPath)
	if err != nil {
		return nil, false, nil
	}
	defer f.Close()
	var all []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		all = append(all, sc.Text())
	}
	if len(all) <= lines {
		return all, false, nil
	}
	return all[len(all)-lines:], true, nil
}

// Cancel terminates the given job IDs using os.Process (cross-platform).
func (s *AsyncBashService) Cancel(jobIDs []string) (cancelled, notFound []string) {
	for _, id := range jobIDs {
		job, err := s.repo.FindByID(id)
		if err != nil || job.Status.IsTerminal() {
			notFound = append(notFound, id)
			continue
		}
		if job.PID > 0 {
			if proc, err := os.FindProcess(job.PID); err == nil {
				_ = proc.Signal(os.Interrupt)
				time.Sleep(killGrace)
				_ = proc.Kill()
			}
		}
		now := time.Now()
		code := -1
		_ = s.repo.UpdateStatus(id, domain.AsyncJobStatusCancelled, &code, &now)
		cancelled = append(cancelled, id)
	}
	return
}

// List returns recent jobs for a workspace.
func (s *AsyncBashService) List(workspaceID string, limit int) ([]domain.AsyncBashJob, error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	return s.repo.ListByWorkspace(workspaceID, limit)
}

// PurgeExpired removes jobs past their TTL.
func (s *AsyncBashService) PurgeExpired() (int64, error) {
	return s.repo.DeleteExpired()
}
