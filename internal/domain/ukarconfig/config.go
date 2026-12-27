// Package ukarconfig defines the UkarConfig aggregate — the UKAR self-configuration
// that agents can read and modify via MCP tools without editing YAML manually.
package ukarconfig

import (
	"errors"
	"fmt"
	"strconv"
)

// ThinkingTier controls the Ollama reasoning depth.
type ThinkingTier string

const (
	ThinkingNone ThinkingTier = "none"
	ThinkingLite ThinkingTier = "lite"
	ThinkingFull ThinkingTier = "full"
)

// ToolOutputFormat controls the MCP tool response format.
type ToolOutputFormat string

const (
	FormatJSON ToolOutputFormat = "json"
	FormatText ToolOutputFormat = "text"
)

// ErrUnknownKey is returned when an operation targets a key not in the schema.
var ErrUnknownKey = errors.New("ukarconfig: unknown config key")

// UkarConfig is the self-configuration aggregate for the UKAR platform.
type UkarConfig struct {
	OllamaURL            string           `yaml:"ollama_url"`
	DefaultModel         string           `yaml:"default_model"`
	ThinkingTier         ThinkingTier     `yaml:"thinking_tier"`
	ToolOutputFormat     ToolOutputFormat `yaml:"tool_output_format"`
	RAGEnabled           bool             `yaml:"rag_enabled"`
	MaxContextTokens     int              `yaml:"max_context_tokens"`
	DocSummaryAllowCloud bool             `yaml:"docsummary_allow_cloud"` // true lets doc_summarize call a cloud model
}

// Defaults returns an UkarConfig populated with sensible defaults.
// DefaultModel is intentionally empty so unconfigured inference fails closed.
func Defaults() UkarConfig {
	return UkarConfig{
		OllamaURL:            "http://localhost:11434",
		DefaultModel:         "",
		ThinkingTier:         ThinkingNone,
		ToolOutputFormat:     FormatJSON,
		RAGEnabled:           true,
		MaxContextTokens:     200_000,
		DocSummaryAllowCloud: false,
	}
}

// keys lists all valid config keys (single source of truth).
var keys = []string{
	"ollama_url", "default_model", "thinking_tier",
	"tool_output_format", "rag_enabled", "max_context_tokens",
	"docsummary_allow_cloud",
}

// Keys returns all valid config key names.
func Keys() []string { return append([]string(nil), keys...) }

// Get returns the string representation of the named key.
func (c *UkarConfig) Get(key string) (string, error) {
	switch key {
	case "ollama_url":
		return c.OllamaURL, nil
	case "default_model":
		return c.DefaultModel, nil
	case "thinking_tier":
		return string(c.ThinkingTier), nil
	case "tool_output_format":
		return string(c.ToolOutputFormat), nil
	case "rag_enabled":
		return strconv.FormatBool(c.RAGEnabled), nil
	case "max_context_tokens":
		return strconv.Itoa(c.MaxContextTokens), nil
	case "docsummary_allow_cloud":
		return strconv.FormatBool(c.DocSummaryAllowCloud), nil
	}
	return "", ErrUnknownKey
}

// Set parses value and assigns it to the named key, returning ErrUnknownKey or
// a parse error when the key or value is invalid.
func (c *UkarConfig) Set(key, value string) error {
	switch key {
	case "ollama_url":
		c.OllamaURL = value
	case "default_model":
		c.DefaultModel = value
	case "thinking_tier":
		switch ThinkingTier(value) {
		case ThinkingNone, ThinkingLite, ThinkingFull:
			c.ThinkingTier = ThinkingTier(value)
		default:
			return fmt.Errorf("ukarconfig: invalid thinking_tier %q (none|lite|full)", value)
		}
	case "tool_output_format":
		switch ToolOutputFormat(value) {
		case FormatJSON, FormatText:
			c.ToolOutputFormat = ToolOutputFormat(value)
		default:
			return fmt.Errorf("ukarconfig: invalid tool_output_format %q (json|text)", value)
		}
	case "rag_enabled":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("ukarconfig: rag_enabled must be true|false: %w", err)
		}
		c.RAGEnabled = b
	case "max_context_tokens":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return fmt.Errorf("ukarconfig: max_context_tokens must be positive integer: %w", err)
		}
		c.MaxContextTokens = n
	case "docsummary_allow_cloud":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("ukarconfig: docsummary_allow_cloud must be true or false (got %q): %w", value, err)
		}
		c.DocSummaryAllowCloud = b
	default:
		return ErrUnknownKey
	}
	return nil
}

// Reset resets the named key to its default value.
func (c *UkarConfig) Reset(key string) error {
	d := Defaults()
	v, err := d.Get(key)
	if err != nil {
		return err
	}
	return c.Set(key, v)
}
