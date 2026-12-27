package agentfactory

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/baldaworks/runtime/v2/agentconfig"
)

func TestLocalACPProcessAndSessionDirectory(t *testing.T) {
	t.Setenv("GO_AGENTFACTORY_PRIVATE", "parent-only")
	t.Chdir(t.TempDir())
	if err := os.Mkdir("project", 0700); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs("project")
	if err != nil {
		t.Fatal(err)
	}

	logPath := filepath.Join(t.TempDir(), "methods")
	inherit := false
	cfg := &agentconfig.ACPConfig{
		Cmd:        helperACPCommand(t),
		InheritEnv: &inherit,
		Env: map[string]string{
			"GO_AGENTFACTORY_METHOD_LOG": logPath,
			"GO_AGENTFACTORY_CHECK_EXEC": "1",
		},
	}
	var stderr bytes.Buffer
	f := New(map[string]agentconfig.Config{
		"fixture": {Type: agentconfig.AgentTypeGenericACP, GenericACP: cfg},
	}, nil, WithStderrWriter(&stderr))
	req := BuildRequest{AgentID: "fixture", WorkingDirectory: "project"}
	product, err := f.BuildProduct(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := product.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := fixtureTurn(t, t.Context(), product.Agent); err != nil {
		t.Fatal(err)
	}
	if err := product.Close(); err != nil {
		t.Fatal(err)
	}
	if got := stderr.String(); got != want {
		t.Errorf("process working directory = %q, want %q", got, want)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for line := range bytes.Lines(data) {
		var call struct {
			Method string
			Params struct{ CWD string }
		}
		if err := json.Unmarshal(line, &call); err != nil {
			t.Fatal(err)
		}
		if call.Method == "session/new" {
			if call.Params.CWD != want {
				t.Errorf("session cwd = %q, want %q", call.Params.CWD, want)
			}
			return
		}
	}
	t.Fatal("missing session/new")
}

func TestLocalACPRejectsMissingDirectoryBeforeStartup(t *testing.T) {
	f := New(map[string]agentconfig.Config{
		"fixture": {Type: agentconfig.AgentTypeGenericACP, GenericACP: &agentconfig.ACPConfig{Cmd: helperACPCommand(t)}},
	}, nil)
	if _, err := f.BuildProduct(t.Context(), BuildRequest{
		AgentID: "fixture", WorkingDirectory: filepath.Join(t.TempDir(), "missing"),
	}); err == nil {
		t.Fatal("BuildProduct accepted a nonexistent local directory")
	}
}
