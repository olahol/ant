package ant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	defaultOpenRouterBaseURL = "https://openrouter.ai/api/v1"
	defaultOpenRouterModel   = "openai/gpt-oss-20b"
)

type createResponseRequest struct {
	Model string             `json:"model"`
	Input []json.RawMessage  `json:"input"`
	Tools []responseToolItem `json:"tools,omitempty"`
}

type responseToolItem struct {
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type responseInputItem struct {
	Type      string `json:"type"`
	Role      string `json:"role,omitempty"`
	Content   string `json:"content,omitempty"`
	ID        string `json:"id,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Output    string `json:"output,omitempty"`
}

type createResponseResponse struct {
	Error  *responseError    `json:"error"`
	Output []json.RawMessage `json:"output"`
	Usage  responseUsage     `json:"usage"`
}

type responseUsage struct {
	TotalTokens int `json:"total_tokens"`
}

type responseError struct {
	Message string `json:"message"`
}

type responseOutputItem struct {
	Type    string                  `json:"type"`
	Role    string                  `json:"role"`
	Content []responseOutputContent `json:"content"`
}

type responseOutputContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responseOutputFunctionCall struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// OpenRouterModel implements Model using OpenRouterModel's Responses API.
type OpenRouterModel struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
	model      string
}

// NewOpenRouterModel creates an OpenRouter Responses API model client.
func NewOpenRouterModel(transport http.RoundTripper, openRouterAPIKey string, model string) *OpenRouterModel {
	return &OpenRouterModel{
		httpClient: &http.Client{Transport: transport},
		baseURL:    defaultOpenRouterBaseURL,
		apiKey:     openRouterAPIKey,
		model:      model,
	}
}

// Send creates a non-streaming response via POST /responses.
func (s *OpenRouterModel) Send(ctx context.Context, req ModelRequest) (ModelResponse, error) {
	body := createResponseRequest{
		Model: s.model,
		Input: toResponseInputItems(req.Messages),
		Tools: toResponseToolItems(req.Tools),
	}

	data, err := json.Marshal(body)
	if err != nil {
		return ModelResponse{}, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(s.baseURL, "/")+"/responses",
		bytes.NewReader(data),
	)
	if err != nil {
		return ModelResponse{}, fmt.Errorf("build request: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+s.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return ModelResponse{}, fmt.Errorf("post /responses: %w", err)
	}
	defer httpResp.Body.Close()

	respBytes, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return ModelResponse{}, fmt.Errorf("read response body: %w", err)
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return ModelResponse{}, fmt.Errorf("openrouter /responses returned %s: %s", httpResp.Status, strings.TrimSpace(string(respBytes)))
	}

	var apiResp createResponseResponse
	if err := json.Unmarshal(respBytes, &apiResp); err != nil {
		return ModelResponse{}, fmt.Errorf("decode response: %w", err)
	}

	if apiResp.Error != nil {
		return ModelResponse{}, fmt.Errorf("openrouter error: %s", apiResp.Error.Message)
	}

	messages, done := fromResponseOutputItems(apiResp.Output)
	return ModelResponse{
		Done:        done,
		Messages:    messages,
		TotalTokens: apiResp.Usage.TotalTokens,
	}, nil
}

func toResponseInputItems(messages []Message) []json.RawMessage {
	items := make([]json.RawMessage, 0, len(messages))
	marshal := func(v any) {
		b, _ := json.Marshal(v)
		items = append(items, b)
	}
	for _, msg := range messages {
		switch msg := msg.(type) {
		case UserMessage:
			marshal(responseInputItem{
				Type:    "message",
				Role:    "user",
				Content: msg.Content,
			})
		case AssistantMessage:
			marshal(responseInputItem{
				Type:    "message",
				Role:    "assistant",
				Content: msg.Content,
			})
		case SystemMessage:
			marshal(responseInputItem{
				Type:    "message",
				Role:    "system",
				Content: msg.Content,
			})
		case ToolOutputMessage:
			marshal(responseInputItem{
				Type:   "function_call_output",
				CallID: msg.ToolCallID,
				Output: formatToolOutput(msg),
			})
		case ToolCallMessage:
			marshal(responseInputItem{
				Type:      "function_call",
				ID:        msg.ID,
				CallID:    msg.ToolCallID,
				Name:      msg.Name,
				Arguments: string(msg.Arguments),
			})
		case ReasoningMessage:
			items = append(items, msg.Opaque)
		}
	}
	return items
}

func formatToolOutput(msg ToolOutputMessage) string {
	output := struct {
		Status string `json:"status"`
		Output string `json:"output,omitempty"`
		Error  string `json:"error,omitempty"`
	}{Status: "success", Output: msg.Content}

	if msg.Error != "" {
		output.Status = "error"
		output.Output = ""
		output.Error = msg.Error
	}

	data, err := json.Marshal(output)
	if err != nil {
		fallback := struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}{Status: "error", Error: "failed to marshal tool output"}
		if b, _ := json.Marshal(fallback); b != nil {
			return string(b)
		}
		return `{"status":"error","error":"failed to marshal tool output"}`
	}
	return string(data)
}

func fromResponseOutputItems(output []json.RawMessage) (messages []Message, done bool) {
	done = true
	hasNonReasoning := false
	for _, raw := range output {
		var base struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &base); err != nil {
			continue
		}
		switch base.Type {
		case "message":
			hasNonReasoning = true
			var item responseOutputItem
			if err := json.Unmarshal(raw, &item); err != nil {
				continue
			}
			var content strings.Builder
			for _, c := range item.Content {
				if c.Type == "output_text" || c.Type == "text" {
					content.WriteString(c.Text)
				}
			}
			var msg Message
			switch item.Role {
			case "user":
				msg = UserMessage{Content: content.String()}
			case "assistant":
				msg = AssistantMessage{Content: content.String()}
			case "system":
				msg = SystemMessage{Content: content.String()}
			default:
				continue
			}
			messages = append(messages, msg)
		case "function_call":
			done = false
			hasNonReasoning = true
			var fc responseOutputFunctionCall
			if err := json.Unmarshal(raw, &fc); err != nil {
				continue
			}
			var argumentError string
			if fc.Arguments != "" && !json.Valid([]byte(fc.Arguments)) {
				argumentError = fmt.Sprintf("invalid tool arguments: %s", fc.Arguments)
			}
			messages = append(messages, ToolCallMessage{
				ID:            fc.ID,
				ToolCallID:    fc.CallID,
				Name:          parseFunctionName(fc.Name),
				Arguments:     json.RawMessage(fc.Arguments),
				ArgumentError: argumentError,
			})
		case "reasoning":
			messages = append(messages, ReasoningMessage{Opaque: raw})
		}
	}

	if !hasNonReasoning && len(messages) > 0 {
		done = false
	}

	return messages, done
}

func parseFunctionName(fullName string) (name string) {
	parts := strings.SplitN(fullName, "<|channel|>", 2)
	if len(parts) == 2 {
		return parts[0]
	}

	return fullName
}

func toResponseToolItems(tools []ModelTool) []responseToolItem {
	items := make([]responseToolItem, 0, len(tools))
	for _, tool := range tools {
		items = append(items, responseToolItem{
			Type:        "function",
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  parametersSchema(tool.Parameters),
		})
	}
	return items
}

// parametersSchema encodes params as a JSON Schema object, the wire format
// OpenRouter expects for a tool's parameters.
func parametersSchema(params []ModelToolParameters) map[string]any {
	properties := map[string]any{}
	required := []string{}

	for _, param := range params {
		prop := parameterTypeSchema(param.Type)
		if param.Description != "" {
			prop["description"] = param.Description
		}
		properties[param.Name] = prop

		if param.Required {
			required = append(required, param.Name)
		}
	}

	schema := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func parameterTypeSchema(t ParameterType) map[string]any {
	switch t := t.(type) {
	case StringType:
		return map[string]any{"type": "string"}
	case NumberType:
		return map[string]any{"type": "number"}
	case BooleanType:
		return map[string]any{"type": "boolean"}
	case ArrayType:
		return map[string]any{
			"type":  "array",
			"items": parameterTypeSchema(t.Items),
		}
	case ObjectType:
		return parametersSchema(t.Properties)
	default:
		return map[string]any{}
	}
}
