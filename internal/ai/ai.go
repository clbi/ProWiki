// Package ai holds the model provider abstraction and the assistant loop
// (ADR 0007, backlog G-15 and G-16). Providers turn a conversation with tool
// definitions into the model's next message; the loop runs tools between
// turns and stops for the user's confirmation before tools that change data.
package ai

import (
	"context"
	"encoding/json"
	"errors"
)

// Roles of a message.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Message is one turn of a conversation.
type Message struct {
	Role    string  `json:"role"`
	Content []Block `json:"content"`
}

// Block is one part of a message: text, a tool call by the model, or the
// result of a tool call.
type Block struct {
	Text       string      `json:"text,omitempty"`
	ToolUse    *ToolUse    `json:"toolUse,omitempty"`
	ToolResult *ToolResult `json:"toolResult,omitempty"`
}

// ToolUse is the model asking to run a tool.
type ToolUse struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolResult answers a ToolUse.
type ToolResult struct {
	ToolUseID string `json:"toolUseId"`
	Content   string `json:"content"`
	IsError   bool   `json:"isError,omitempty"`
}

// ToolSpec describes a tool to the model.
type ToolSpec struct {
	Name        string
	Description string
	Schema      map[string]any
}

// Request is what the model is asked.
type Request struct {
	System    string
	Messages  []Message
	Tools     []ToolSpec
	MaxTokens int
}

// Usage counts tokens.
type Usage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

// Response is the model's next message.
type Response struct {
	Message Message
	// StopReason is "end_turn", "tool_use", "max_tokens" or a provider value.
	StopReason string
	Usage      Usage
}

// Provider talks to a model. onText receives text as it streams; it may be nil.
type Provider interface {
	Converse(ctx context.Context, req Request, onText func(string)) (Response, error)
	// Name and Model identify the provider and model for the run log.
	Name() string
	Model() string
}

// ErrNotConfigured is returned when no provider is set up.
var ErrNotConfigured = errors.New("ai: no model provider is configured")
