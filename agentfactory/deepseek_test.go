package agentfactory

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/baldaworks/runtime/v2/agentproduct"
	"github.com/baldaworks/runtime/v2/appconfig"
	"github.com/baldaworks/runtime/v2/mcpregistry"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestDeepSeekReplacementRetainsEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Thinking struct{ Type string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if r.URL.Path != "/proxy/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" || req.Thinking.Type != "disabled" || req.Model != hostedNewModel {
			t.Errorf("unexpected request %s %+v", r.URL, req)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:1")
	var cfg appconfig.RuntimeConfig
	err := appconfig.DecodeSettings(map[string]any{
		"providers": map[string]any{
			"ds": map[string]any{
				"type":     "deepseek",
				"deepseek": map[string]any{"api_key": "test-key", "model": hostedOldModel, "base_url": srv.URL + "/proxy", "reasoning_effort": "none"},
			},
		},
	}, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	factory := New(cfg.Providers, mcpregistry.New(nil))
	if err := factory.ValidateAgent("ds"); err != nil {
		t.Fatal(err)
	}
	preferred := "override"
	product, err := factory.BuildProduct(t.Context(), BuildRequest{AgentID: "ds", WorkingDirectory: t.TempDir(), ModelOverride: &preferred})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = product.Close() }()
	changed := product.Control.ChangeModel(t.Context(), newHostedControlSession(t), hostedNewModel)
	if changed.Status != agentproduct.ModelReplacement || changed.Replacement == nil {
		t.Fatalf("change: %v", changed.Status)
	}
	defer func() { _ = changed.Replacement.Close() }()
	r, err := runner.New(runner.Config{AppName: "test", Agent: changed.Replacement.Agent, SessionService: session.InMemoryService(), AutoCreateSession: true})
	if err != nil {
		t.Fatal(err)
	}
	var answer string
	for ev, err := range r.Run(t.Context(), "user", "session", genai.NewContentFromText("hi", genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			t.Fatal(err)
		}
		if ev.Content != nil && ev.IsFinalResponse() {
			answer = ev.Content.Parts[0].Text
		}
	}
	if answer != "ok" {
		t.Fatalf("answer: %q", answer)
	}
}
