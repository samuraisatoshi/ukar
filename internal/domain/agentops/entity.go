package agentops

import "time"

// ThinkResult holds the structured output of a ThinkAboutIt call.
type ThinkResult struct {
	Prompt    string    `json:"prompt"`
	Thought   string    `json:"thought"`
	Timestamp time.Time `json:"timestamp"`
}

// SmalltalkLevel controls verbosity of smalltalk responses.
type SmalltalkLevel string

const (
	LevelOff   SmalltalkLevel = "off"
	LevelLite  SmalltalkLevel = "lite"
	LevelFull  SmalltalkLevel = "full"
	LevelUltra SmalltalkLevel = "ultra"
)

// SmalltalkState captures the current smalltalk mode state.
type SmalltalkState struct {
	Level        SmalltalkLevel `json:"level"`
	Enabled      bool           `json:"enabled"` // derived: Level != off
	MessageCount int            `json:"message_count"`
	LastToggled  time.Time      `json:"last_toggled"`
}

// ThinkRound holds the output of one reasoning round.
type ThinkRound struct {
	Round  int    `json:"round"`
	Role   string `json:"role"` // "producer" | "reviewer" | "synthesizer"
	Output string `json:"output"`
}

// MultiRoundThinkResult is the output of a multi-round Ollama reasoning session.
type MultiRoundThinkResult struct {
	Prompt      string       `json:"prompt"`
	Rounds      []ThinkRound `json:"rounds"`
	FinalThought string      `json:"final_thought"`
	Timestamp   time.Time    `json:"timestamp"`
}
