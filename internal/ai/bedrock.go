package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

// Bedrock calls a model through the AWS Bedrock Converse API. Credentials
// come from the AWS default chain: environment variables, a shared profile,
// web identity (Kubernetes), or the ECS/EC2 instance role. ProWiki never
// stores AWS keys.
type Bedrock struct {
	client *bedrockruntime.Client
	model  string
}

var (
	bedrockMu      sync.Mutex
	bedrockClients = map[string]*bedrockruntime.Client{}
)

// NewBedrock returns a provider for model in region. Clients are cached per
// region so credentials are resolved once.
func NewBedrock(ctx context.Context, region, model string) (*Bedrock, error) {
	region, model = strings.TrimSpace(region), strings.TrimSpace(model)
	if region == "" || model == "" {
		return nil, ErrNotConfigured
	}
	bedrockMu.Lock()
	defer bedrockMu.Unlock()
	c, ok := bedrockClients[region]
	if !ok {
		cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
		if err != nil {
			return nil, fmt.Errorf("ai: load AWS configuration: %w", err)
		}
		c = bedrockruntime.NewFromConfig(cfg)
		bedrockClients[region] = c
	}
	return &Bedrock{client: c, model: model}, nil
}

// Name implements Provider.
func (b *Bedrock) Name() string { return "bedrock" }

// Model implements Provider.
func (b *Bedrock) Model() string { return b.model }

// Converse implements Provider with ConverseStream.
func (b *Bedrock) Converse(ctx context.Context, req Request, onText func(string)) (Response, error) {
	in := &bedrockruntime.ConverseStreamInput{ModelId: aws.String(b.model)}
	if req.System != "" {
		in.System = []types.SystemContentBlock{&types.SystemContentBlockMemberText{Value: req.System}}
	}
	if req.MaxTokens > 0 {
		in.InferenceConfig = &types.InferenceConfiguration{MaxTokens: aws.Int32(int32(req.MaxTokens))}
	}
	for _, m := range req.Messages {
		msg, err := toBedrockMessage(m)
		if err != nil {
			return Response{}, err
		}
		in.Messages = append(in.Messages, msg)
	}
	if len(req.Tools) > 0 {
		tc := &types.ToolConfiguration{}
		for _, t := range req.Tools {
			tc.Tools = append(tc.Tools, &types.ToolMemberToolSpec{Value: types.ToolSpecification{
				Name:        aws.String(t.Name),
				Description: aws.String(t.Description),
				InputSchema: &types.ToolInputSchemaMemberJson{Value: document.NewLazyDocument(t.Schema)},
			}})
		}
		in.ToolConfig = tc
	}

	out, err := b.client.ConverseStream(ctx, in)
	if err != nil {
		return Response{}, fmt.Errorf("bedrock: %w", err)
	}
	stream := out.GetStream()
	defer stream.Close()

	resp := Response{Message: Message{Role: RoleAssistant}}
	var text strings.Builder
	type pendingTool struct {
		id, name string
		input    strings.Builder
	}
	var tool *pendingTool
	var reason *Thinking
	var reasonText strings.Builder
	var redacted []byte
	flushText := func() {
		if text.Len() > 0 {
			resp.Message.Content = append(resp.Message.Content, Block{Text: text.String()})
			text.Reset()
		}
	}
	for ev := range stream.Events() {
		switch e := ev.(type) {
		case *types.ConverseStreamOutputMemberContentBlockStart:
			if s, ok := e.Value.Start.(*types.ContentBlockStartMemberToolUse); ok {
				flushText()
				tool = &pendingTool{id: aws.ToString(s.Value.ToolUseId), name: aws.ToString(s.Value.Name)}
			}
		case *types.ConverseStreamOutputMemberContentBlockDelta:
			switch d := e.Value.Delta.(type) {
			case *types.ContentBlockDeltaMemberText:
				text.WriteString(d.Value)
				if onText != nil {
					onText(d.Value)
				}
			case *types.ContentBlockDeltaMemberReasoningContent:
				if reason == nil {
					flushText()
					reason = &Thinking{Provider: "bedrock"}
					reasonText.Reset()
					redacted = nil
				}
				switch r := d.Value.(type) {
				case *types.ReasoningContentBlockDeltaMemberText:
					reasonText.WriteString(r.Value)
				case *types.ReasoningContentBlockDeltaMemberSignature:
					reason.Signature += r.Value
				case *types.ReasoningContentBlockDeltaMemberRedactedContent:
					redacted = append(redacted, r.Value...)
				}
			case *types.ContentBlockDeltaMemberToolUse:
				if tool != nil {
					tool.input.WriteString(aws.ToString(d.Value.Input))
				}
			}
		case *types.ConverseStreamOutputMemberContentBlockStop:
			if reason != nil {
				reason.Text = reasonText.String()
				if len(redacted) > 0 {
					reason.Redacted = base64.StdEncoding.EncodeToString(redacted)
				}
				resp.Message.Content = append(resp.Message.Content, Block{Thinking: reason})
				reason = nil
			}
			if tool != nil {
				input := json.RawMessage(tool.input.String())
				if len(input) == 0 || !json.Valid(input) {
					input = json.RawMessage("{}")
				}
				resp.Message.Content = append(resp.Message.Content, Block{ToolUse: &ToolUse{ID: tool.id, Name: tool.name, Input: input}})
				tool = nil
			}
		case *types.ConverseStreamOutputMemberMessageStop:
			resp.StopReason = string(e.Value.StopReason)
		case *types.ConverseStreamOutputMemberMetadata:
			if u := e.Value.Usage; u != nil {
				resp.Usage.InputTokens = int(aws.ToInt32(u.InputTokens))
				resp.Usage.OutputTokens = int(aws.ToInt32(u.OutputTokens))
			}
		}
	}
	if err := stream.Err(); err != nil {
		return Response{}, fmt.Errorf("bedrock: %w", err)
	}
	flushText()
	return resp, nil
}

func toBedrockMessage(m Message) (types.Message, error) {
	msg := types.Message{Role: types.ConversationRole(m.Role)}
	for _, b := range m.Content {
		switch {
		case b.Thinking != nil:
			if b.Thinking.Provider != "bedrock" {
				continue
			}
			if b.Thinking.Redacted != "" {
				raw, err := base64.StdEncoding.DecodeString(b.Thinking.Redacted)
				if err != nil {
					return msg, fmt.Errorf("ai: redacted reasoning: %w", err)
				}
				msg.Content = append(msg.Content, &types.ContentBlockMemberReasoningContent{Value: &types.ReasoningContentBlockMemberRedactedContent{Value: raw}})
			} else {
				msg.Content = append(msg.Content, &types.ContentBlockMemberReasoningContent{Value: &types.ReasoningContentBlockMemberReasoningText{
					Value: types.ReasoningTextBlock{Text: aws.String(b.Thinking.Text), Signature: aws.String(b.Thinking.Signature)},
				}})
			}
		case b.ToolUse != nil:
			var input any = map[string]any{}
			if len(b.ToolUse.Input) > 0 {
				if err := json.Unmarshal(b.ToolUse.Input, &input); err != nil {
					return msg, fmt.Errorf("ai: tool input: %w", err)
				}
			}
			msg.Content = append(msg.Content, &types.ContentBlockMemberToolUse{Value: types.ToolUseBlock{
				ToolUseId: aws.String(b.ToolUse.ID), Name: aws.String(b.ToolUse.Name), Input: document.NewLazyDocument(input),
			}})
		case b.ToolResult != nil:
			status := types.ToolResultStatusSuccess
			if b.ToolResult.IsError {
				status = types.ToolResultStatusError
			}
			msg.Content = append(msg.Content, &types.ContentBlockMemberToolResult{Value: types.ToolResultBlock{
				ToolUseId: aws.String(b.ToolResult.ToolUseID),
				Content:   []types.ToolResultContentBlock{&types.ToolResultContentBlockMemberText{Value: b.ToolResult.Content}},
				Status:    status,
			}})
		case b.Text != "":
			msg.Content = append(msg.Content, &types.ContentBlockMemberText{Value: b.Text})
		}
	}
	if len(msg.Content) == 0 {
		return msg, errors.New("ai: empty message")
	}
	return msg, nil
}
