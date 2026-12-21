package hostedagent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestOpenAIToolAliasHistory(t *testing.T) {
	const name = "balda.control.shutdown"
	long := strings.Repeat("x", 65)
	collision := stableOpenAIFunctionAlias(name, nil, nil)
	for _, names := range [][]string{{name, long, collision, name}, {collision, long, name, long}} {
		var decls []*genai.FunctionDeclaration
		for _, n := range names {
			decls = append(decls, &genai.FunctionDeclaration{Name: n})
		}
		req := &model.LLMRequest{
			Config: &genai.GenerateContentConfig{
				Tools:      []*genai.Tool{{FunctionDeclarations: decls}},
				ToolConfig: &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{AllowedFunctionNames: []string{name}}},
			},
			Contents: []*genai.Content{{Role: genai.RoleModel, Parts: []*genai.Part{
				genai.NewPartFromFunctionCall(name, nil),
				genai.NewPartFromFunctionCall(" removed.tool ", nil),
			}}},
		}
		wire, reverse := aliasRequest(req)
		got := wire.Config.Tools[0].FunctionDeclarations
		if len(got) != 3 {
			t.Fatalf("got %d declarations, want 3", len(got))
		}
		for i, d := range got {
			if !isValidOpenAIFuncName(d.Name) {
				t.Fatalf("invalid name %q", d.Name)
			}
			if names[i] == collision {
				if d.Name != collision {
					t.Errorf("changed valid name to %q", d.Name)
				}
			} else if reverse[d.Name] != names[i] || d.Name == collision {
				t.Errorf("unexpected alias %q for %q", d.Name, names[i])
			}
			if decls[i].Name != names[i] {
				t.Fatal("changed shared declaration")
			}
		}
		parts := wire.Contents[0].Parts
		alias := parts[0].FunctionCall.Name
		if reverse[alias] != name || alias != wire.Config.ToolConfig.FunctionCallingConfig.AllowedFunctionNames[0] || reverse[parts[1].FunctionCall.Name] != " removed.tool " {
			t.Fatalf("history mismatch: %v", reverse)
		}
		if req.Contents[0].Parts[0].FunctionCall.Name != name || req.Config.ToolConfig.FunctionCallingConfig.AllowedFunctionNames[0] != name {
			t.Fatal("changed shared history or tool choice")
		}
	}
}

func TestOpenAIModelGenerateContentToolCallWireContract(t *testing.T) {
	const name = "balda.list_vaults"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request %s %s or authorization", r.Method, r.URL.Path)
		}
		var body struct {
			Model string
			Tools []struct {
				Function struct {
					Name       string
					Parameters map[string]any
				}
			}
			Messages []struct {
				ToolCalls  []struct{ Function struct{ Name string } } `json:"tool_calls"`
				ToolCallID string                                     `json:"tool_call_id"`
			}
			ResponseFormat struct{ Type string } `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.Model != "test-model" || len(body.Tools) != 1 || len(body.Messages) != 3 {
			t.Errorf("unexpected request %+v", body)
			return
		}
		fn := body.Tools[0].Function
		if !isValidOpenAIFuncName(fn.Name) || fn.Parameters["type"] != "object" || body.ResponseFormat.Type != "json_schema" {
			t.Errorf("unexpected tool or schema: %+v", body)
		}
		if len(body.Messages[0].ToolCalls) != 1 || body.Messages[0].ToolCalls[0].Function.Name != fn.Name || body.Messages[1].ToolCallID != "old" {
			t.Errorf("history: %+v", body.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"call-1","type":"function","function":{"name":%q,"arguments":"{\"limit\":2}"}}]}}]}`, fn.Name)
	}))
	defer server.Close()
	t.Setenv("OPENAI_BASE_URL", server.URL+"/v1")
	m, err := NewOpenAIModel("test-key", "test-model")
	if err != nil {
		t.Fatal(err)
	}
	if !m.Capabilities().AcceptsOutputSchemaAndTools {
		t.Fatal("expected simultaneous tools and schema")
	}
	req := &model.LLMRequest{
		Contents: []*genai.Content{
			{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{ID: "old", Name: name, Args: map[string]any{}}}}},
			{Role: genai.RoleUser, Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{ID: "old", Name: name, Response: map[string]any{"output": "ok"}}}}},
			genai.NewContentFromText("list vaults", genai.RoleUser)},
		Config: &genai.GenerateContentConfig{ResponseMIMEType: "application/json", ResponseSchema: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{"ok": {Type: genai.TypeBoolean}}},
			Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{{Name: name, Parameters: &genai.Schema{Type: genai.TypeObject}}}}}},
	}
	for resp, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatal(err)
		}
		call := resp.Content.Parts[0].FunctionCall
		if call == nil || call.ID != "call-1" || call.Name != name || call.Args["limit"] != float64(2) {
			t.Fatalf("unexpected tool call %+v", call)
		}
		return
	}
	t.Fatal("no response")
}
