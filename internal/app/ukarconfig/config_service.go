package ukarconfig

import (
	"sync"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ukarconfig"
)

// Repo is the persistence port for UkarConfig.
type Repo interface {
	Load() (domain.UkarConfig, error)
	Save(domain.UkarConfig) error
}

// ConfigService manages the UKAR self-configuration with thread-safe access.
type ConfigService struct {
	repo Repo
	mu   sync.RWMutex
	cfg  domain.UkarConfig
}

func NewConfigService(repo Repo) (*ConfigService, error) {
	cfg, err := repo.Load()
	if err != nil {
		return nil, err
	}
	return &ConfigService{repo: repo, cfg: cfg}, nil
}

func (s *ConfigService) Get(key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Get(key)
}

func (s *ConfigService) List() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(domain.Keys()))
	for _, k := range domain.Keys() {
		v, _ := s.cfg.Get(k)
		out[k] = v
	}
	return out
}

func (s *ConfigService) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.cfg.Set(key, value); err != nil {
		return err
	}
	return s.repo.Save(s.cfg)
}

func (s *ConfigService) Reset(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.cfg.Reset(key); err != nil {
		return err
	}
	return s.repo.Save(s.cfg)
}
