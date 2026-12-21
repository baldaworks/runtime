package hostedagent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestOpenAIModelTimeout(t *testing.T) {
	defaultModel, err := NewOpenAIModel("key", "model")
	if err != nil {
		t.Fatal(err)
	}
	if defaultModel.client.Timeout != 30*time.Second {
		t.Fatalf("default timeout = %v", defaultModel.client.Timeout)
	}
	configuredModel, err := NewOpenAIModelWithTimeout("key", "model", 180*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if configuredModel.client.Timeout != 180*time.Second {
		t.Fatalf("configured timeout = %v", configuredModel.client.Timeout)
	}
	if _, err := NewOpenAIModelWithTimeout("key", "model", 0); err == nil {
		t.Fatal("zero timeout accepted")
	}
	if _, err := NewOpenAIModelWithOptions("key", "model", OpenAIModelOptions{ReasoningEffort: "high"}); err == nil {
		t.Fatal("high reasoning effort accepted without reasoning-content round trip")
	}
}

func TestOpenAIModelReasoningEffortWire(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "https://openai.example/v1")
	for _, tc := range []struct {
		deepSeek        bool
		reasoningEffort string
	}{{false, ""}, {false, reasoningEffortNone}, {true, ""}, {true, reasoningEffortNone}} {
		var m *OpenAIModel
		var err error
		opts := OpenAIModelOptions{ReasoningEffort: tc.reasoningEffort}
		endpoint := "https://openai.example/v1/chat/completions"
		if tc.deepSeek {
			endpoint = "https://api.deepseek.com/chat/completions"
			m, err = NewDeepSeekModel("key", "deepseek-v4-pro", "", opts)
		} else {
			m, err = NewOpenAIModelWithOptions("key", "test-model", opts)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := m.Capabilities().AcceptsOutputSchemaAndTools; got == tc.deepSeek {
			t.Fatalf("deepseek=%t: native schema with tools=%t", tc.deepSeek, got)
		}
		m.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				return nil, err
			}
			if r.URL.String() != endpoint {
				t.Errorf("got URL %s, want %s", r.URL, endpoint)
			}
			thinking, hasThinking := payload["thinking"].(map[string]any)
			effort, hasEffort := payload["reasoning_effort"]
			wantThinking := tc.deepSeek && tc.reasoningEffort == reasoningEffortNone
			wantEffort := !tc.deepSeek && tc.reasoningEffort == reasoningEffortNone
			if hasThinking != wantThinking || hasEffort != wantEffort ||
				(hasThinking && thinking["type"] != "disabled") || (hasEffort && effort != reasoningEffortNone) {
				t.Errorf("provider options %+v: unexpected payload %v", tc, payload)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)), Header: http.Header{"Content-Type": {"application/json"}}, Request: r}, nil
		})
		req := &model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)}}
		var text string
		for resp, err := range m.GenerateContent(context.Background(), req, false) {
			if err != nil {
				t.Fatal(err)
			}
			text = resp.Content.Parts[0].Text
		}
		if text != "ok" {
			t.Fatalf("got %q", text)
		}
	}
}
