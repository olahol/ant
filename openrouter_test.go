package ant

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type errorBody struct{}

func (errorBody) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func (errorBody) Close() error {
	return nil
}

func TestOpenRouterModelSend(t *testing.T) {
	request := ModelRequest{
		Messages: Messages{
			SystemMessage{Content: "sys"},
			UserMessage{Content: "hello"},
			AssistantMessage{Content: "welcome"},
			ToolOutputMessage{ToolCallID: "call-ok", Content: "ok"},
			ToolOutputMessage{ToolCallID: "call-error", Error: "failed"},
			ToolCallMessage{ID: "fc1", ToolCallID: "call1", Name: "echo", Arguments: json.RawMessage(`{"text":"hi"}`)},
			ReasoningMessage{Opaque: json.RawMessage(`{"type":"reasoning","id":"r1"}`)},
		},
		Tools: []ModelTool{{
			Name:        "echo",
			Description: "echoes text",
			Parameters: []ModelToolParameters{{
				Name:        "text",
				Description: "input",
				Type:        StringType{},
				Required:    true,
			}, {
				Name: "count",
				Type: NumberType{},
			}, {
				Name: "enabled",
				Type: BooleanType{},
			}, {
				Name: "tags",
				Type: ArrayType{Items: StringType{}},
			}, {
				Name: "config",
				Type: ObjectType{Properties: []ModelToolParameters{{Name: "active", Type: BooleanType{}}}},
			}, {
				Name: "unknown",
			}},
		}},
	}
	wantRequest := createResponseRequest{
		Model: "test-model",
		Input: []json.RawMessage{
			json.RawMessage(`{"type":"message","role":"system","content":"sys"}`),
			json.RawMessage(`{"type":"message","role":"user","content":"hello"}`),
			json.RawMessage(`{"type":"message","role":"assistant","content":"welcome"}`),
			json.RawMessage(`{"type":"function_call_output","call_id":"call-ok","output":"{\"status\":\"success\",\"output\":\"ok\"}"}`),
			json.RawMessage(`{"type":"function_call_output","call_id":"call-error","output":"{\"status\":\"error\",\"error\":\"failed\"}"}`),
			json.RawMessage(`{"type":"function_call","id":"fc1","call_id":"call1","name":"echo","arguments":"{\"text\":\"hi\"}"}`),
			json.RawMessage(`{"type":"reasoning","id":"r1"}`),
		},
		Tools: []responseToolItem{{
			Type:        "function",
			Name:        "echo",
			Description: "echoes text",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text":    map[string]any{"type": "string", "description": "input"},
					"count":   map[string]any{"type": "number"},
					"enabled": map[string]any{"type": "boolean"},
					"tags": map[string]any{
						"type":  "array",
						"items": map[string]any{"type": "string"},
					},
					"config": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"active": map[string]any{"type": "boolean"},
						},
					},
					"unknown": map[string]any{},
				},
				"required": []any{"text"},
			},
		}},
	}

	testCases := []struct {
		desc           string
		status         int
		body           string
		request        *ModelRequest
		baseURL        string
		transportError error
		responseBody   io.ReadCloser
		want           ModelResponse
		wantErr        string
	}{
		{
			desc:   "assistant response",
			status: http.StatusOK,
			body:   `{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi"}]}],"usage":{"total_tokens":7}}`,
			want: ModelResponse{
				Done:        true,
				Messages:    Messages{AssistantMessage{Content: "hi"}},
				TotalTokens: 7,
			},
		},
		{
			desc:   "tool call response",
			status: http.StatusOK,
			body:   `{"output":[{"type":"function_call","id":"fc1","call_id":"call1","name":"echo","arguments":"{\"text\":\"hi\"}"}],"usage":{"total_tokens":9}}`,
			want: ModelResponse{
				Messages: Messages{ToolCallMessage{
					ID:         "fc1",
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(`{"text":"hi"}`),
				}},
				TotalTokens: 9,
			},
		},
		{
			desc:    "HTTP error",
			status:  http.StatusTooManyRequests,
			body:    " rate limited \n",
			wantErr: "openrouter /responses returned 429 Too Many Requests: rate limited",
		},
		{
			desc:    "API error",
			status:  http.StatusOK,
			body:    `{"error":{"message":"denied"}}`,
			wantErr: "openrouter error: denied",
		},
		{
			desc:    "invalid response",
			status:  http.StatusOK,
			body:    `{`,
			wantErr: "decode response:",
		},
		{
			desc: "invalid request",
			request: &ModelRequest{Messages: Messages{
				ReasoningMessage{Opaque: json.RawMessage(`{`)},
			}},
			wantErr: "marshal request:",
		},
		{
			desc:    "invalid base URL",
			baseURL: ":",
			wantErr: "build request:",
		},
		{
			desc:           "transport error",
			transportError: errors.New("transport failed"),
			wantErr:        "transport failed",
		},
		{
			desc:         "response read error",
			responseBody: errorBody{},
			wantErr:      "read response body: read failed",
		},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if tC.transportError != nil {
					return nil, tC.transportError
				}

				if req.Method != http.MethodPost {
					t.Errorf("Method = %q, want %q", req.Method, http.MethodPost)
				}
				if req.URL.String() != "https://example.test/api/v1/responses" {
					t.Errorf("URL = %q, want %q", req.URL, "https://example.test/api/v1/responses")
				}
				if got := req.Header.Get("Authorization"); got != "Bearer secret" {
					t.Errorf("Authorization = %q, want %q", got, "Bearer secret")
				}
				if got := req.Header.Get("Content-Type"); got != "application/json" {
					t.Errorf("Content-Type = %q, want %q", got, "application/json")
				}

				data, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatalf("ReadAll: unexpected error: %v", err)
				}

				var body createResponseRequest
				if err := json.Unmarshal(data, &body); err != nil {
					t.Fatalf("Unmarshal request: unexpected error: %v", err)
				}
				if !reflect.DeepEqual(body, wantRequest) {
					t.Errorf("request body = %+v, want %+v", body, wantRequest)
				}
				if tC.responseBody != nil {
					return &http.Response{
						StatusCode: http.StatusOK,
						Status:     "200 OK",
						Body:       tC.responseBody,
					}, nil
				}

				recorder := httptest.NewRecorder()
				recorder.WriteHeader(tC.status)
				_, _ = recorder.Write([]byte(tC.body))
				return recorder.Result(), nil
			})

			model := NewOpenRouterModel(transport, "secret", "test-model")
			model.baseURL = "https://example.test/api/v1/"
			if tC.baseURL != "" {
				model.baseURL = tC.baseURL
			}
			actualRequest := request
			if tC.request != nil {
				actualRequest = *tC.request
			}
			got, err := model.Send(t.Context(), actualRequest)

			if tC.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tC.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, tC.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tC.want) {
				t.Errorf("response = %+v, want %+v", got, tC.want)
			}
		})
	}
}

func TestFromResponseOutputItems(t *testing.T) {
	testCases := []struct {
		desc   string
		output []json.RawMessage
		want   Messages
		done   bool
	}{
		{
			desc: "message roles",
			output: []json.RawMessage{
				json.RawMessage(`{`),
				json.RawMessage(`{"type":"message","role":"user","content":[{"type":"text","text":"user"}]}`),
				json.RawMessage(`{"type":"message","role":"system","content":[{"type":"output_text","text":"system"}]}`),
				json.RawMessage(`{"type":"message","role":"other","content":[]}`),
				json.RawMessage(`{"type":"message","role":"assistant","content":"invalid"}`),
			},
			want: Messages{
				UserMessage{Content: "user"},
				SystemMessage{Content: "system"},
			},
			done: true,
		},
		{
			desc: "function calls",
			output: []json.RawMessage{
				json.RawMessage(`{"type":"function_call","id":"fc1","call_id":"call1","name":"noop","arguments":""}`),
				json.RawMessage(`{"type":"function_call","id":"fc2","call_id":"call2","name":"echo<|channel|>analysis","arguments":"{"}`),
				json.RawMessage(`{"type":"function_call","id":1}`),
			},
			want: Messages{
				ToolCallMessage{ID: "fc1", ToolCallID: "call1", Name: "noop", Arguments: json.RawMessage("")},
				ToolCallMessage{
					ID:            "fc2",
					ToolCallID:    "call2",
					Name:          "echo",
					Arguments:     json.RawMessage(`{`),
					ArgumentError: "invalid tool arguments: {",
				},
			},
		},
		{
			desc: "reasoning only",
			output: []json.RawMessage{
				json.RawMessage(`{"type":"reasoning","id":"r1"}`),
				json.RawMessage(`{"type":"unknown"}`),
			},
			want: Messages{
				ReasoningMessage{Opaque: json.RawMessage(`{"type":"reasoning","id":"r1"}`)},
			},
		},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			messages, done := fromResponseOutputItems(tC.output)
			if !reflect.DeepEqual(messages, tC.want) {
				t.Errorf("messages = %+v, want %+v", messages, tC.want)
			}
			if done != tC.done {
				t.Errorf("done = %t, want %t", done, tC.done)
			}
		})
	}
}
