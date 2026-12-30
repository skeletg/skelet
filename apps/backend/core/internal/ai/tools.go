package ai

// Tool calling for the agentic Signals chat: instead of pre-stuffing data into the prompt, the caller offers Tools and loops - the model answers or asks for calls, the caller executes them re-checking permissions, until a final text answer - both providers do this with different wire formats, absorbed here so callers see tool calls and results, never provider JSON

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

const DefaultWindowDays = 30 // the look-back a tool uses when the caller names none

type Tool struct {
	Name        string
	Description string
	Schema      map[string]any // JSON Schema object for the input - an empty object means "no arguments"
	Effect      Effect
	Idempotent  bool // calling it again with the same arguments changes nothing more
}

// Effect is what a tool does to the store, for clients deciding what to confirm with the user - the zero value is the cautious one
type Effect int

const (
	Destroys Effect = iota // changes something in a way a later call can't put back
	Writes
	Reads
)

type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

type ToolResult struct { // fed back to the model as ChatMessage{Role:"tool", ToolResults: ...}
	ID      string
	Content string
	IsError bool
}

type ChatTurn struct { // one of the two - final assistant text with ToolCalls empty, or tool calls the caller must execute
	Text      string
	ToolCalls []ToolCall
	Usage     Usage
	Thinking  string
	Model     string          // the model that answered - the fallback's when the main one failed
	blocks    json.RawMessage // the Anthropic reply's content as sent, thinking blocks included
}

// Usage is what a call was billed for - Input excludes the cached tokens, which the provider prices apart
type Usage struct {
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
}

func (u Usage) Add(o Usage) Usage {
	return Usage{Input: u.Input + o.Input, Output: u.Output + o.Output, CacheRead: u.CacheRead + o.CacheRead, CacheWrite: u.CacheWrite + o.CacheWrite}
}

type anthropicUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
}

func (u anthropicUsage) usage() Usage {
	return Usage{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens}
}

type openaiUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (u openaiUsage) usage() Usage {
	cached := min(u.PromptTokensDetails.CachedTokens, u.PromptTokens)
	return Usage{Input: u.PromptTokens - cached, Output: u.CompletionTokens, CacheRead: cached}
}

// The assistant message to append before the tool results. On Anthropic it replays the reply's blocks unchanged - the current models pass their reasoning across the loop in thinking blocks, and those must come back byte for byte
func (t ChatTurn) AsMessage() ChatMessage {
	return ChatMessage{Role: "assistant", Text: t.Text, ToolCalls: t.ToolCalls, blocks: t.blocks}
}

// Both built-in providers support tool calling, so this is really the operator kill switch (ai/llm/tools=false) for models and endpoints that don't - a false drops the caller back to snapshot mode
func (s *Service) SupportsTools(ctx context.Context) bool {
	if s.cfg == nil {
		return false
	}
	v, err := s.cfg.GetBool(ctx, cfgTools, config.DefaultScope)
	if err != nil {
		return true // default-on, matching the config default
	}
	return v
}

// Per-customer profiles and records - defaults true, and operators turn it off to keep personal data out of the LLM provider. A failed read counts as off: a privacy switch that flips open on a database hiccup protects nothing
func (s *Service) AllowCustomerData(ctx context.Context) bool {
	if s.cfg == nil {
		return false
	}
	v, err := s.cfg.GetBool(ctx, cfgAllowCustomerData, config.DefaultScope)
	return err == nil && v
}

// ONE turn - to continue, the caller executes the returned calls and appends turn.AsMessage() followed by a ChatMessage{Role:"tool", ToolResults: ...} before calling again, and tools=nil gives a plain completion that still reads tool history. system and tools must stay identical across a conversation's calls, since changing either invalidates the thinking blocks replayed from earlier turns
func (s *Service) ChatWithTools(ctx context.Context, system string, messages []ChatMessage, tools []Tool, maxTokens int) (ChatTurn, error) {
	return s.chatWithTools(ctx, system, messages, tools, maxTokens, false, "")
}

func (s *Service) chatWithTools(ctx context.Context, system string, messages []ChatMessage, tools []Tool, maxTokens int, thinking bool, effort string) (ChatTurn, error) {
	if !s.envEnabled {
		return ChatTurn{}, ErrDisabled
	}
	if !s.enabled(ctx) {
		return ChatTurn{}, ErrNotConfigured
	}
	pc := s.providerConfig(ctx)
	if !pc.hasCredentials() {
		return ChatTurn{}, ErrNotConfigured
	}
	if len(messages) == 0 {
		return ChatTurn{}, apperr.Invalid("ai: no messages")
	}
	var turn ChatTurn
	used, err := s.failover(ctx, pc, pc.model, func(m string) error {
		p := pc
		p.model = m
		var err error
		if p.provider == providerOpenAI {
			turn, err = s.openaiChatTools(ctx, p, system, messages, tools, maxTokens)
		} else {
			turn, err = s.anthropicChatTools(ctx, p, system, messages, tools, maxTokens, thinking, effort)
		}
		return err
	})
	turn.Model = used
	return turn, err
}

// ---- Anthropic (Messages API, tool_use / tool_result blocks) ----

func (s *Service) anthropicChatTools(ctx context.Context, pc providerCfg, system string, messages []ChatMessage, tools []Tool, maxTokens int, thinking bool, effort string) (ChatTurn, error) {
	msgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		switch {
		case len(m.ToolResults) > 0:
			blocks := make([]map[string]any, 0, len(m.ToolResults))
			for _, tr := range m.ToolResults {
				blocks = append(blocks, map[string]any{
					"type":        "tool_result",
					"tool_use_id": tr.ID,
					"content":     tr.Content,
					"is_error":    tr.IsError,
				})
			}
			if strings.TrimSpace(m.Text) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": blocks})
		case len(m.ToolCalls) > 0 && len(m.blocks) > 0:
			msgs = append(msgs, map[string]any{"role": "assistant", "content": m.blocks})
		case len(m.ToolCalls) > 0:
			blocks := make([]map[string]any, 0, len(m.ToolCalls)+1)
			if strings.TrimSpace(m.Text) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
			}
			for _, tc := range m.ToolCalls {
				input := json.RawMessage(tc.Input)
				if len(input) == 0 {
					input = json.RawMessage("{}")
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": input,
				})
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": blocks})
		default:
			msgs = append(msgs, map[string]any{"role": chatRole(m.Role), "content": m.Text})
		}
	}
	cacheTail(msgs)
	payload := map[string]any{"messages": msgs}
	if system != "" { // the marker caches the tools, which render first, along with the prompt
		payload["system"] = []map[string]any{{"type": "text", "text": system, "cache_control": ephemeral()}}
	}
	if len(tools) > 0 {
		payload["tools"] = anthropicTools(tools)
	}
	headers := pc.anthropicRequest(payload, pc.model, maxTokens, effort)
	if thinking && thinksByDefault(pc.model) { // billed the same as the empty blocks these models return by default
		payload["thinking"] = map[string]any{"type": "adaptive", "display": "summarized"}
	}
	data, err := s.post(ctx, pc.baseURL+"/v1/messages", headers, payload)
	if err != nil {
		return ChatTurn{}, err
	}
	var raw struct {
		Content json.RawMessage `json:"content"`
	}
	var out struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
		} `json:"content"`
		Usage anthropicUsage `json:"usage"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return ChatTurn{}, apperr.New("PROVIDER_BAD_RESPONSE", apperr.ClassUnavailable, "ai: the provider's answer is not JSON").Because(err)
	}
	if err := anthropicStop(out.StopReason); err != nil {
		return ChatTurn{Usage: out.Usage.usage()}, err
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return ChatTurn{}, apperr.New("PROVIDER_BAD_RESPONSE", apperr.ClassUnavailable, "ai: the provider's answer is not JSON").Because(err)
	}
	turn := ChatTurn{blocks: raw.Content, Usage: out.Usage.usage()}
	var sb strings.Builder
	var thoughts []string
	for _, c := range out.Content {
		switch c.Type {
		case "text":
			sb.WriteString(c.Text)
		case "thinking":
			if t := strings.TrimSpace(c.Thinking); t != "" {
				thoughts = append(thoughts, t)
			}
		case "tool_use":
			turn.ToolCalls = append(turn.ToolCalls, ToolCall{ID: c.ID, Name: c.Name, Input: c.Input})
		}
	}
	turn.Text = strings.TrimSpace(sb.String())
	turn.Thinking = strings.Join(thoughts, "\n\n")
	return turn, nil
}

func ephemeral() map[string]any { return map[string]any{"type": "ephemeral"} }

// cacheTail marks the newest message, so a tool loop's next round reads everything before it from the cache instead of paying for it again
func cacheTail(msgs []map[string]any) {
	if len(msgs) == 0 {
		return
	}
	last := msgs[len(msgs)-1]
	switch content := last["content"].(type) {
	case string:
		if strings.TrimSpace(content) != "" {
			last["content"] = []map[string]any{{"type": "text", "text": content, "cache_control": ephemeral()}}
		}
	case []map[string]any:
		if len(content) > 0 {
			content[len(content)-1]["cache_control"] = ephemeral()
		}
	}
}

func anthropicTools(tools []Tool) []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		schema := t.Schema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, map[string]any{
			"name":         t.Name,
			"description":  t.Description,
			"input_schema": schema,
		})
	}
	return out
}

// ---- OpenAI-compatible (Chat Completions, tool_calls / role:"tool") ----

func (s *Service) openaiChatTools(ctx context.Context, pc providerCfg, system string, messages []ChatMessage, tools []Tool, maxTokens int) (ChatTurn, error) {
	msgs := make([]map[string]any, 0, len(messages)+1)
	if system != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": system})
	}
	for _, m := range messages {
		switch {
		case len(m.ToolResults) > 0:
			for _, tr := range m.ToolResults {
				msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": tr.ID, "content": tr.Content})
			}
			if strings.TrimSpace(m.Text) != "" {
				msgs = append(msgs, map[string]any{"role": "user", "content": m.Text})
			}
		case len(m.ToolCalls) > 0:
			calls := make([]map[string]any, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				args := strings.TrimSpace(string(tc.Input))
				if args == "" {
					args = "{}"
				}
				calls = append(calls, map[string]any{
					"id":       tc.ID,
					"type":     "function",
					"function": map[string]any{"name": tc.Name, "arguments": args},
				})
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": m.Text, "tool_calls": calls})
		default:
			msgs = append(msgs, map[string]any{"role": chatRole(m.Role), "content": m.Text})
		}
	}
	payload := map[string]any{"model": pc.model, pc.openaiMaxTokensField(): maxTokens, "messages": msgs}
	if len(tools) > 0 {
		payload["tools"] = openaiTools(tools)
	}
	headers := map[string]string{}
	if pc.apiKey != "" {
		headers["Authorization"] = "Bearer " + pc.apiKey
	}
	data, err := s.post(ctx, pc.baseURL+"/chat/completions", headers, payload)
	if err != nil {
		return ChatTurn{}, err
	}
	var out struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage openaiUsage `json:"usage"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return ChatTurn{}, apperr.New("PROVIDER_BAD_RESPONSE", apperr.ClassUnavailable, "ai: the provider's answer is not JSON").Because(err)
	}
	if len(out.Choices) == 0 {
		return ChatTurn{Usage: out.Usage.usage()}, apperr.New("PROVIDER_BAD_RESPONSE", apperr.ClassUnavailable, "ai: empty response")
	}
	if err := openaiStop(out.Choices[0].FinishReason); err != nil {
		return ChatTurn{Usage: out.Usage.usage()}, err
	}
	msg := out.Choices[0].Message
	turn := ChatTurn{Text: strings.TrimSpace(msg.Content), Usage: out.Usage.usage(), Thinking: strings.TrimSpace(msg.ReasoningContent)}
	for _, tc := range msg.ToolCalls {
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		turn.ToolCalls = append(turn.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Input: json.RawMessage(args)})
	}
	return turn, nil
}

func openaiTools(tools []Tool) []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		params := t.Schema
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, map[string]any{
			"type":     "function",
			"function": map[string]any{"name": t.Name, "description": t.Description, "parameters": params},
		})
	}
	return out
}
