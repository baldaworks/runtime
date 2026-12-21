package agentconfig

import (
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestDeepSeekConfig(t *testing.T) {
	var cfg Config
	if err := yaml.Unmarshal([]byte(`type: deepseek
deepseek:
  api_key: key
  model: deepseek-v4-pro
  base_url: https://proxy.example/v1
  reasoning_effort: none
  timeout: 180s
`), &cfg); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	got, err := NormalizeConfig(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.DriverType != AgentTypeDeepSeek || got.Type != AgentTypeDeepSeek || !IsHostedType(got.Type) || got.Model != "deepseek-v4-pro" || got.APIKey != "key" || got.BaseURL != "https://proxy.example/v1" || got.ReasoningEffort != "none" || got.Timeout != 180*time.Second {
		t.Fatalf("normalized: %+v", got)
	}
	for _, invalid := range []string{"relative/path", "ftp://example.org", "https://user@example.org", "https://example.org/?token=secret"} {
		cfg.DeepSeek.BaseURL = invalid
		if _, err := NormalizeConfig(cfg, ""); err == nil || cfg.Validate() == nil {
			t.Errorf("accepted base_url %q", invalid)
		}
	}
}
