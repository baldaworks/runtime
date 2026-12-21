package hostedagent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/genai"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestStreamRestoresToolName(t *testing.T) {
	const name = "balda.workspace.read"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Stream bool
			Tools  []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Stream || len(body.Tools) != 1 {
			t.Errorf("stream request: %+v, %v", body, err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"abc","type":"function","function":{"name":%q,"arguments":"{"}}]}}]}

data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`, body.Tools[0].Function.Name)
	}))
	defer srv.Close()
	t.Setenv("OPENAI_BASE_URL", srv.URL)
	m, err := NewOpenAIModel("key", "test")
	if err != nil {
		t.Fatal(err)
	}
	req := &model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("read", genai.RoleUser)}, Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{{Name: name}}}}}}
	var got string
	for resp, err := range m.GenerateContent(t.Context(), req, true) {
		if err != nil {
			t.Fatal(err)
		}
		if resp.Content == nil {
			continue
		}
		for _, part := range resp.Content.Parts {
			if call := part.FunctionCall; call != nil && !resp.Partial {
				got = call.Name
			}
		}
	}
	if got != name {
		t.Fatalf("got tool %q, want %q", got, name)
	}
}

func TestDeepSeekToolRoundTrip(t *testing.T) {
	const name = "balda.test.ping"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Thinking struct{ Type string }
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role       string
				Content    string
				ToolCallID string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Thinking.Type != "disabled" || len(body.Tools) != 1 || len(body.Messages) == 0 {
			t.Errorf("request: %+v, %v", body, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		last := body.Messages[len(body.Messages)-1]
		if last.Role == "user" {
			_, _ = fmt.Fprintf(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"abc","type":"function","function":{"name":%q,"arguments":"{\"value\":\"ping\"}"}}]}}]}`, body.Tools[0].Function.Name)
			return
		}
		if last.Role != "tool" || last.ToolCallID != "abc" || !strings.Contains(last.Content, "ping-ok") {
			t.Errorf("tool result: %+v", last)
		}
		_, _ = fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`)
	}))
	defer srv.Close()
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:1")
	m, err := NewDeepSeekModel("test-key", "deepseek-v4-pro", srv.URL+"/v1", OpenAIModelOptions{ReasoningEffort: "none"})
	if err != nil {
		t.Fatal(err)
	}
	ping, err := functiontool.New(functiontool.Config{Name: name, Description: "Ping"}, func(_ agent.Context, args pingArgs) (pingResult, error) {
		return pingResult{Value: args.Value + "-ok"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ag, err := New(Config{Name: "hosted", Model: m, Tools: []tool.Tool{ping}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := runner.New(runner.Config{AppName: "test", Agent: ag, SessionService: session.InMemoryService(), AutoCreateSession: true})
	if err != nil {
		t.Fatal(err)
	}
	var answer string
	for ev, err := range r.Run(t.Context(), "u", "s", genai.NewContentFromText("ping", genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			t.Fatal(err)
		}
		if ev.Content != nil && ev.IsFinalResponse() {
			answer = ev.Content.Parts[0].Text
		}
	}
	if answer != "done" {
		t.Fatalf("answer: %q", answer)
	}
}
