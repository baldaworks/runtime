package agentfactory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/baldaworks/runtime/v2/agentconfig"
	"github.com/baldaworks/runtime/v2/agentproduct"
	"github.com/metalagman/go-adk-acpagent/v3/stdio"
	"google.golang.org/adk/v2/session"
)

const remoteCWD = "/remote/only/project with spaces "

func TestACPStreamIsPerBuild(t *testing.T) {
	dir := t.TempDir()
	localLog := filepath.Join(dir, "local")
	remoteLog := filepath.Join(dir, "remote")
	local := &agentconfig.ACPConfig{
		Cmd: helperACPCommand(t),
		Env: map[string]string{"GO_AGENTFACTORY_METHOD_LOG": localLog},
	}
	f := New(map[string]agentconfig.Config{
		"provider": {Type: agentconfig.AgentTypeOpenCodeACP, OpenCodeACP: local},
	}, nil)
	t.Run("local", func(t *testing.T) {
		t.Parallel()
		p, err := f.BuildProduct(t.Context(), BuildRequest{AgentID: "provider", WorkingDirectory: dir})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		if err := fixtureTurn(t, t.Context(), p.Agent); err != nil {
			t.Fatal(err)
		}
		checkACPStreamLog(t, localLog, dir)
	})
	t.Run("injected", func(t *testing.T) {
		t.Parallel()
		// The fixture process stands in for a remote endpoint. Only its dialer
		// knows the directory and environment of the actual process.
		endpoint := stdio.Command{
			Args: helperACPCommand(t), Dir: dir,
			Env: []string{"GO_AGENTFACTORY_METHOD_LOG=" + remoteLog},
		}
		var calls atomic.Int32
		preferred := "fixture-model"
		req := BuildRequest{
			Name: "stream-backend", AgentID: "provider", WorkingDirectory: remoteCWD,
			ModelOverride: &preferred,
			MCPServerIDs:  []string{"unknown-local-mcp"},
			ACPDial: func(ctx context.Context) (io.ReadWriteCloser, error) {
				calls.Add(1)
				return endpoint.Dial(ctx)
			},
		}
		data, err := json.Marshal(req)
		if err != nil || bytes.Contains(data, []byte("ACPDial")) {
			t.Fatalf("serialize request: %s, %v", data, err)
		}
		p, err := f.BuildProduct(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		if calls.Load() != 0 || p.Agent.Name() != req.Name || p.Control == nil {
			t.Fatal("expected lazy construction with control and stable identity")
		}
		created, err := session.InMemoryService().Create(t.Context(), &session.CreateRequest{AppName: "stream", UserID: "u"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		got := p.Control.Inspect(ctx, created.Session)
		cancel()
		if got.Status != agentproduct.ControlReady || got.CurrentModel != preferred {
			t.Fatalf("Inspect = %#v", got)
		}
		if err := fixtureTurn(t, t.Context(), p.Agent); err != nil {
			t.Fatal(err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 1 {
			t.Fatalf("dialed %d times for one product", calls.Load())
		}
		checkACPStreamLog(t, remoteLog, remoteCWD)
	})
}

func checkACPStreamLog(t *testing.T, path, cwd string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(data, []byte(`"method":"session/prompt"`)) != 1 || bytes.Count(data, []byte(`"method":"initialize"`)) != 1 {
		t.Fatalf("expected one initialize and one prompt: %s", data)
	}
	for line := range bytes.Lines(data) {
		var call struct {
			Method string
			Params struct {
				CWD        string
				MCPServers []any
			}
		}
		if err := json.Unmarshal(line, &call); err != nil {
			t.Fatal(err)
		}
		if call.Method == "session/new" && (call.Params.CWD != cwd || len(call.Params.MCPServers) != 0) {
			t.Fatalf("wrong cwd or local MCP leaked: %s", line)
		}
	}
}

func TestACPStreamBypassesLocalRecipes(t *testing.T) {
	marker := "local-secret"
	block := &agentconfig.ACPConfig{
		Cmd: []string{" "},
		Env: map[string]string{"invalid=name": marker},
	}
	f := New(map[string]agentconfig.Config{
		"generic":  {Type: agentconfig.AgentTypeGenericACP, GenericACP: &agentconfig.ACPConfig{}},
		"codex":    {Type: agentconfig.AgentTypeCodexACP, CodexACP: block, MCPServers: []string{marker}},
		"opencode": {Type: agentconfig.AgentTypeOpenCodeACP, OpenCodeACP: block, MCPServers: []string{marker}},
	}, nil)
	for _, id := range []string{"generic", "codex", "opencode"} {
		t.Run(id, func(t *testing.T) {
			if err := f.ValidateAgent(id); err == nil {
				t.Fatal("invalid local recipe passed validation")
			}
			req := BuildRequest{AgentID: id, WorkingDirectory: t.TempDir()}
			if _, err := f.Build(t.Context(), req); err == nil {
				t.Fatal("invalid local recipe launched")
			}
			req.WorkingDirectory = remoteCWD
			refused := errors.New("dial failed")
			calls := 0
			req.ACPDial = func(context.Context) (io.ReadWriteCloser, error) {
				calls++
				return nil, refused
			}
			if _, err := f.Build(t.Context(), req); !errors.Is(err, refused) || calls != 1 {
				t.Fatalf("expected a single dial without local fallback, got %d calls, %v", calls, err)
			}
		})
	}
}

func TestACPStreamInvalidRequestsNeverDial(t *testing.T) {
	f := New(map[string]agentconfig.Config{
		"hosted":   {Type: agentconfig.AgentTypeOpenAI, OpenAI: &agentconfig.LocalAPIConfig{APIKey: "key", Model: "fixture"}},
		"pool":     {Type: agentconfig.AgentTypePool, PoolConfig: &agentconfig.PoolConfig{Members: []string{"acp"}}},
		"acp":      {Type: agentconfig.AgentTypeOpenCodeACP, OpenCodeACP: &agentconfig.ACPConfig{}},
		"mixed":    {Type: agentconfig.AgentTypeCodexACP, CodexACP: &agentconfig.ACPConfig{}, OpenCodeACP: &agentconfig.ACPConfig{}},
		"mismatch": {Type: agentconfig.AgentTypeCodexACP, OpenCodeACP: &agentconfig.ACPConfig{}},
	}, nil)
	for _, tc := range []struct{ id, cwd string }{
		{"hosted", remoteCWD}, {"pool", remoteCWD}, {"mixed", remoteCWD}, {"mismatch", remoteCWD},
		{"acp", ""}, {"acp", "."}, {"acp", " /relative"}, {"acp", "/bad\x00dir"},
	} {
		req := BuildRequest{AgentID: tc.id, WorkingDirectory: tc.cwd, ACPDial: func(context.Context) (io.ReadWriteCloser, error) {
			t.Fatal("unexpected dial")
			return nil, nil
		}}
		if _, err := f.Build(t.Context(), req); err == nil {
			t.Errorf("unexpected success for %q working directory %q", tc.id, tc.cwd)
		}
	}
}

func TestACPStreamOpeningCancellation(t *testing.T) {
	f := New(map[string]agentconfig.Config{
		"agent": {Type: agentconfig.AgentTypeCodexACP, CodexACP: &agentconfig.ACPConfig{}},
	}, nil, WithACPInitializeTimeout(50*time.Millisecond))
	_, err := f.Build(t.Context(), BuildRequest{
		AgentID: "agent", WorkingDirectory: remoteCWD,
		ACPDial: func(ctx context.Context) (io.ReadWriteCloser, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("opening error = %v, want deadline exceeded", err)
	}
}

func TestOpenACPProbe(t *testing.T) {
	dir := t.TempDir()
	for _, remote := range []bool{false, true} {
		log := filepath.Join(t.TempDir(), "rpc")
		local := &agentconfig.ACPConfig{Cmd: helperACPCommand(t), Env: map[string]string{"GO_AGENTFACTORY_METHOD_LOG": log}}
		req := BuildRequest{AgentID: "agent", WorkingDirectory: dir, MCPServerIDs: []string{"must-not-resolve"}}
		if remote {
			local = &agentconfig.ACPConfig{}
			req.WorkingDirectory = remoteCWD
			req.ACPDial = stdio.Command{Args: helperACPCommand(t), Dir: dir, Env: []string{"GO_AGENTFACTORY_METHOD_LOG=" + log}}.Dial
		}
		f := New(map[string]agentconfig.Config{"agent": {Type: agentconfig.AgentTypeOpenCodeACP, OpenCodeACP: local}}, nil)
		probe, err := f.OpenACPProbe(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		snap := probe.Snapshot()
		if err := probe.Close(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(log)
		if err != nil || len(snap.Options) != 1 || bytes.Contains(data, []byte("session/prompt")) || bytes.Contains(data, []byte("must-not-resolve")) || !bytes.Contains(data, []byte(req.WorkingDirectory)) {
			t.Fatalf("unexpected probe %s %v", data, err)
		}
	}
}
