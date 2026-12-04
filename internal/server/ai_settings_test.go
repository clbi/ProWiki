package server

import (
	"context"
	"testing"

	"github.com/clbi/prowiki/internal/ai"
	"github.com/clbi/prowiki/internal/settings"
)

func TestValidateAISettings(t *testing.T) {
	ok := []settings.AI{
		{Provider: "bedrock", AssistantEnabled: true, BedrockRegion: "eu-north-1", BedrockModel: "m"},
		{Provider: "anthropic", AssistantEnabled: true},
		{Provider: "anthropic", AssistantEnabled: true, Model: "claude-sonnet-5-5", BaseURL: "https://gateway.example.com/"},
		{Provider: "openai", AssistantEnabled: true, Model: "gpt-5"},
		{Provider: "openai", AssistantEnabled: true, Model: "llama3", BaseURL: "http://ollama:11434/v1"},
		{Provider: "azure-openai", AssistantEnabled: true, Model: "dep", BaseURL: "https://res.openai.azure.com"},
		{Provider: "azure-openai"},
	}
	for _, s := range ok {
		if err := validateAISettings(&s); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	bad := []settings.AI{
		{Provider: "gemini"},
		{Provider: "openai", AssistantEnabled: true},
		{Provider: "azure-openai", AssistantEnabled: true, Model: "dep"},
		{Provider: "openai", Model: "m", BaseURL: "ftp://x"},
		{Provider: "openai", Model: "m", BaseURL: "https://user:pw@x"},
		{Provider: "bedrock", AssistantEnabled: true, BedrockRegion: "eu-north-1"},
	}
	for _, s := range bad {
		if err := validateAISettings(&s); err == nil {
			t.Errorf("%+v accepted", s)
		}
	}
	s := settings.AI{Provider: "anthropic", BaseURL: "https://g.example.com/"}
	_ = validateAISettings(&s)
	if s.BaseURL != "https://g.example.com" || s.ActiveModel() != ai.DefaultAnthropicModel {
		t.Errorf("normalised: %+v %q", s, s.ActiveModel())
	}
}

func TestDefaultProvider(t *testing.T) {
	keys := ai.Keys{Anthropic: "a", OpenAI: "o", AzureOpenAI: "z"}
	cases := map[string]settings.AI{
		"anthropic":    {Provider: "anthropic", AssistantEnabled: true},
		"openai":       {Provider: "openai", AssistantEnabled: true, Model: "gpt-5"},
		"azure-openai": {Provider: "azure-openai", AssistantEnabled: true, Model: "dep", BaseURL: "https://res.openai.azure.com"},
	}
	for name, s := range cases {
		p, err := defaultProvider(context.Background(), s, keys)
		if err != nil || p.Name() != name {
			t.Errorf("%s: %v %v", name, p, err)
		}
	}
	if _, err := defaultProvider(context.Background(), cases["anthropic"], ai.Keys{}); err == nil {
		t.Error("anthropic without a key")
	}
	if _, err := defaultProvider(context.Background(), settings.AI{Provider: "openai", Model: "m"}, keys); err != ai.ErrNotConfigured {
		t.Errorf("disabled: %v", err)
	}
}
