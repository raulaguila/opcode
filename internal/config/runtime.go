package config

import "fmt"

// RuntimeConfig bounds one agent turn, including queued instructions.
type RuntimeConfig struct {
	WebSearch         bool    `json:"webSearch,omitempty"`
	Mode              string  `json:"mode,omitempty"`
	MaxSteps          int     `json:"maxSteps,omitempty"`   // 0: no cap; a run stops when it makes no progress
	MaxSeconds        int     `json:"maxSeconds,omitempty"` // 0: no cap; idle and first-token timeouts still apply
	ToolBudget        int     `json:"toolBudget,omitempty"`
	FirstTokenTimeout int     `json:"firstTokenTimeout,omitempty"`
	MaxCost           float64 `json:"maxCost,omitempty"`     // dollars per turn; 0: no cap
	Checkpoints       bool    `json:"checkpoints,omitempty"` // commit each finished plan step, off the default branch
	AutoChecks        bool    `json:"autoChecks,omitempty"`  // with no checks configured, adopt the detected ones for this run of opcode
	WaitSeconds       int     `json:"waitSeconds,omitempty"` // 0: approvals and questions wait for the person; otherwise they lapse
	IdleTimeout       int     `json:"idleTimeout,omitempty"`
	EmbeddingModel    string  `json:"embeddingModel,omitempty"`
}

func (r RuntimeConfig) Defaults() RuntimeConfig {
	if r.Mode == "" {
		r.Mode = "execute"
	}
	if r.ToolBudget == 0 {
		r.ToolBudget = 384000
	}
	if r.FirstTokenTimeout == 0 {
		r.FirstTokenTimeout = 300
	}
	if r.IdleTimeout == 0 {
		r.IdleTimeout = 90
	}
	return r
}

func (r RuntimeConfig) Validate() error {
	r = r.Defaults()
	if r.Mode != "ask" && r.Mode != "plan" && r.Mode != "execute" {
		return fmt.Errorf("runtime.mode must be ask, plan or execute")
	}
	if r.MaxSteps < 0 || r.MaxSteps > 500 || r.MaxSeconds < 0 || r.MaxSeconds > 86400 || r.ToolBudget < 4096 || r.ToolBudget > 1048576 || r.FirstTokenTimeout < 1 || r.FirstTokenTimeout > 1800 || r.IdleTimeout < 1 || r.IdleTimeout > 600 || r.WaitSeconds < 0 || r.WaitSeconds > 86400 || r.MaxCost < 0 {
		return fmt.Errorf("invalid runtime limits: maxSteps 0–500 (0: no cap), maxSeconds 0–86400 (0: no cap), toolBudget 4096–1048576, firstTokenTimeout 1–1800 idleTimeout 1–600 and waitSeconds 0–86400 (seconds); maxCost 0 or more dollars")
	}
	if r.EmbeddingModel != "" {
		return EmbeddingConfig{DefaultEmbeddingEndpoint, r.EmbeddingModel}.Validate()
	}
	return nil
}
