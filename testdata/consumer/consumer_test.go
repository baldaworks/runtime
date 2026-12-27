package consumer_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/baldaworks/runtime/v2/agentconfig"
	"github.com/baldaworks/runtime/v2/agentfactory"
	"github.com/baldaworks/runtime/v2/agentproduct"
	acpv2 "github.com/metalagman/go-adk-acpagent/v2"
	acpv3 "github.com/metalagman/go-adk-acpagent/v3"
	"github.com/metalagman/go-adk-acpagent/v3/stdio"
	"google.golang.org/adk/v2/session"
)

// The fixture exposes a model only after the client sends the expected session
// directory and answers a permission request through the configured handler.
func TestMain(m *testing.M) {
	if len(os.Args) != 3 || os.Args[1] != "fixture" {
		os.Exit(m.Run())
	}
	input := json.NewDecoder(os.Stdin)
	var req struct {
		ID     json.RawMessage
		Method string
		Params struct{ CWD string }
	}
	if input.Decode(&req) != nil || req.Method != "initialize" {
		os.Exit(1)
	}
	fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}`+"\n", req.ID)
	if input.Decode(&req) != nil || req.Method != "session/new" || req.Params.CWD != os.Args[2] {
		os.Exit(2)
	}
	fmt.Println(`{"jsonrpc":"2.0","id":42,"method":"session/request_permission","params":{"sessionId":"smoke","toolCall":{"toolCallId":"read"},"options":[{"optionId":"ok","name":"Allow","kind":"allow_once"}]}}`)
	var reply struct {
		Result struct{ Outcome struct{ OptionID string } }
	}
	if input.Decode(&reply) != nil || reply.Result.Outcome.OptionID != "ok" {
		os.Exit(3)
	}
	fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"smoke","configOptions":[{"id":"model","category":"model","name":"Model","type":"select","currentValue":"demo","options":[{"value":"demo","name":"Demo"}]}]}}`+"\n", req.ID)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestConsumer(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	local := t.TempDir()
	const remote = "/remote/project"
	providers := map[string]agentconfig.Config{
		"local": {
			Type:       agentconfig.AgentTypeGenericACP,
			GenericACP: &agentconfig.ACPConfig{Cmd: []string{binary, "fixture", local}},
		},
		"remote": {Type: agentconfig.AgentTypeOpenCodeACP, OpenCodeACP: &agentconfig.ACPConfig{}},
	}
	v2 := agentfactory.WithPermissionHandler(func(_ context.Context, r acpv2.PermissionRequest) (acpv2.PermissionDecision, error) {
		return acpv2.PermissionDecision{OptionID: r.Options[0].ID}, nil
	})
	v3 := agentfactory.WithPermissionHandlerV3(func(_ context.Context, r acpv3.PermissionRequest) (acpv3.PermissionDecision, error) {
		return acpv3.PermissionDecision{OptionID: r.Options[0].ID}, nil
	})
	stream := stdio.Command{Args: []string{binary, "fixture", remote}, Dir: local}
	for _, tc := range []struct {
		req    agentfactory.BuildRequest
		option agentfactory.Option
	}{
		{agentfactory.BuildRequest{AgentID: "local", WorkingDirectory: local}, v2},
		{agentfactory.BuildRequest{AgentID: "remote", WorkingDirectory: remote, ACPDial: stream.Dial}, v3},
	} {
		t.Run(tc.req.AgentID, func(t *testing.T) {
			product, err := agentfactory.New(providers, nil, tc.option).BuildProduct(t.Context(), tc.req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := product.Close(); err != nil {
					t.Error(err)
				}
			}()
			created, err := session.InMemoryService().Create(t.Context(), &session.CreateRequest{AppName: "smoke", UserID: "user"})
			if err != nil {
				t.Fatal(err)
			}
			got := product.Control.Inspect(t.Context(), created.Session)
			if got.Status != agentproduct.ControlReady || got.CurrentModel != "demo" {
				t.Fatalf("model inspection failed: %+v", got)
			}
		})
	}
}
