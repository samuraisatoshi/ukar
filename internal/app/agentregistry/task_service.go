package agentregistry

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// TaskService orchestrates AgentTask lifecycle, delegating to domain methods
// and persisting state via TaskRepository.
type TaskService struct {
	tasks    domain.TaskRepository
	profiles domain.AgentProfileRepo
	clock    domain.Clock
}

// NewTaskService constructs a TaskService with the required dependencies.
func NewTaskService(
	tasks domain.TaskRepository,
	profiles domain.AgentProfileRepo,
	clock domain.Clock,
) *TaskService {
	return &TaskService{tasks: tasks, profiles: profiles, clock: clock}
}

// Submit creates a new task for the given agent with an initial user prompt.
// Returns ErrProfileNotFound if the agent does not exist, or a domain error
// if the agent is not in active status.
func (s *TaskService) Submit(ctx context.Context, agentID domain.AgentProfileID, initialPrompt string) (domain.AgentTask, error) {
	profile, err := s.profiles.FindByID(ctx, agentID)
	if err != nil {
		return domain.AgentTask{}, fmt.Errorf("task.submit: %w", err)
	}
	if profile.Status != domain.StatusActive {
		return domain.AgentTask{}, fmt.Errorf("task.submit: agent %q is not active (status=%q): %w", agentID, profile.Status, domain.ErrAgentNotActive)
	}

	task, err := domain.NewAgentTask(agentID, initialPrompt, s.clock)
	if err != nil {
		return domain.AgentTask{}, fmt.Errorf("task.submit: %w", err)
	}

	if err := s.tasks.Save(ctx, task); err != nil {
		return domain.AgentTask{}, fmt.Errorf("task.submit: persist: %w", err)
	}
	return task, nil
}

// AppendMessage adds a history entry to an existing task.
func (s *TaskService) AppendMessage(ctx context.Context, taskID domain.TaskID, role, content string) (domain.AgentTask, error) {
	task, err := s.tasks.FindByID(ctx, taskID)
	if err != nil {
		return domain.AgentTask{}, fmt.Errorf("task.append: %w", err)
	}
	if err := task.AppendHistory(role, content, s.clock); err != nil {
		return domain.AgentTask{}, fmt.Errorf("task.append: %w", err)
	}
	if err := s.tasks.Save(ctx, task); err != nil {
		return domain.AgentTask{}, fmt.Errorf("task.append: persist: %w", err)
	}
	return task, nil
}

// Complete marks a task as completed, appending the result as an agent message
// and attaching any provided artifacts.
func (s *TaskService) Complete(ctx context.Context, taskID domain.TaskID, result string, artifacts []domain.TaskArtifact) error {
	task, err := s.tasks.FindByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("task.complete: %w", err)
	}
	if result != "" {
		if appendErr := task.AppendHistory("agent", result, s.clock); appendErr != nil {
			return fmt.Errorf("task.complete: append result: %w", appendErr)
		}
	}
	for _, a := range artifacts {
		if addErr := task.AddArtifact(a); addErr != nil {
			return fmt.Errorf("task.complete: add artifact %q: %w", a.Name, addErr)
		}
	}
	if err := task.Complete(s.clock); err != nil {
		return fmt.Errorf("task.complete: %w", err)
	}
	if err := s.tasks.Save(ctx, task); err != nil {
		return fmt.Errorf("task.complete: persist: %w", err)
	}
	return nil
}

// Fail marks a task as failed with the given reason.
func (s *TaskService) Fail(ctx context.Context, taskID domain.TaskID, reason string) error {
	task, err := s.tasks.FindByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("task.fail: %w", err)
	}
	if err := task.Fail(reason, s.clock); err != nil {
		return fmt.Errorf("task.fail: %w", err)
	}
	if err := s.tasks.Save(ctx, task); err != nil {
		return fmt.Errorf("task.fail: persist: %w", err)
	}
	return nil
}

// Cancel cancels an active task.
func (s *TaskService) Cancel(ctx context.Context, taskID domain.TaskID) error {
	task, err := s.tasks.FindByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("task.cancel: %w", err)
	}
	if err := task.Cancel(s.clock); err != nil {
		return fmt.Errorf("task.cancel: %w", err)
	}
	if err := s.tasks.Save(ctx, task); err != nil {
		return fmt.Errorf("task.cancel: persist: %w", err)
	}
	return nil
}

// Get retrieves a task by ID.
func (s *TaskService) Get(ctx context.Context, taskID domain.TaskID) (domain.AgentTask, error) {
	task, err := s.tasks.FindByID(ctx, taskID)
	if err != nil {
		return domain.AgentTask{}, fmt.Errorf("task.get: %w", err)
	}
	return task, nil
}
