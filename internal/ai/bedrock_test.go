package ai

import (
	"encoding/json"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

func TestToBedrockMessage(t *testing.T) {
	m, err := toBedrockMessage(Message{Role: RoleAssistant, Content: []Block{
		{Text: "Looking"},
		{ToolUse: &ToolUse{ID: "1", Name: "get_item", Input: json.RawMessage(`{"key":"P-1"}`)}},
	}})
	if err != nil || m.Role != types.ConversationRoleAssistant || len(m.Content) != 2 {
		t.Fatalf("assistant: %v %+v", err, m)
	}
	if u, ok := m.Content[1].(*types.ContentBlockMemberToolUse); !ok || *u.Value.Name != "get_item" {
		t.Fatalf("tool use: %+v", m.Content[1])
	}
	m, err = toBedrockMessage(Message{Role: RoleUser, Content: []Block{{ToolResult: &ToolResult{ToolUseID: "1", Content: "nope", IsError: true}}}})
	if r, ok := m.Content[0].(*types.ContentBlockMemberToolResult); err != nil || !ok || r.Value.Status != types.ToolResultStatusError {
		t.Fatalf("tool result: %v %+v", err, m)
	}
	if _, err := toBedrockMessage(Message{Role: RoleUser}); err == nil {
		t.Fatal("empty message accepted")
	}
}
