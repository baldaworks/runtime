package hostedagent

import (
	"context"
	"fmt"
	"iter"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/openai/openai-go/v3/option"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"
)

const defaultOpenAITimeout = 30 * time.Second

// OpenAIModel adapts runtime tool names to ADK's Chat Completions model.
type OpenAIModel struct {
	inner  model.LLM
	client *http.Client
}

// OpenAIModelOptions controls optional OpenAI-compatible request behavior.
type OpenAIModelOptions struct {
	// Timeout defaults to 30 seconds when zero.
	Timeout time.Duration
	// ReasoningEffort is omitted when empty. Only "none" is supported.
	ReasoningEffort string
}

// NewOpenAIModel creates an ADK-compatible model backed by the OpenAI API.
func NewOpenAIModel(apiKey, modelName string) (*OpenAIModel, error) {
	return NewOpenAIModelWithOptions(apiKey, modelName, OpenAIModelOptions{})
}

// NewOpenAIModelWithTimeout creates a model with a configured HTTP request timeout.
func NewOpenAIModelWithTimeout(apiKey, modelName string, timeout time.Duration) (*OpenAIModel, error) {
	if timeout <= 0 {
		return nil, fmt.Errorf("openai timeout must be positive")
	}
	return NewOpenAIModelWithOptions(apiKey, modelName, OpenAIModelOptions{Timeout: timeout})
}

// NewOpenAIModelWithOptions creates a model with explicit request options.
func NewOpenAIModelWithOptions(apiKey, modelName string, opts OpenAIModelOptions) (*OpenAIModel, error) {
	if err := ValidateOpenAIModelOptions(apiKey, modelName, opts); err != nil {
		return nil, err
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = defaultOpenAITimeout
	}

	client := &http.Client{Timeout: timeout}
	// Preserve one HTTP attempt per invocation. The runtime owns retries.
	options := []option.RequestOption{option.WithMaxRetries(0)}
	if opts.ReasoningEffort == "none" {
		options = append(options, option.WithJSONSet("thinking.type", "disabled"))
	}
	baseURL := os.Getenv("OPENAI_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	inner, err := openaimodel.NewModel(context.Background(), modelName, &openaimodel.ClientConfig{
		API:        openaimodel.APIChatCompletions,
		APIKey:     apiKey,
		HTTPClient: client,
		BaseURL:    baseURL,
		Options:    options,
	})
	if err != nil {
		return nil, err
	}
	return &OpenAIModel{inner: inner, client: client}, nil
}

// ValidateOpenAIModelOptions checks construction parameters without starting a
// provider, opening MCP connections, or issuing model requests.
func ValidateOpenAIModelOptions(apiKey, modelName string, opts OpenAIModelOptions) error {
	if strings.TrimSpace(apiKey) == "" {
		return fmt.Errorf("api_key is required for openai provider")
	}

	if strings.TrimSpace(modelName) == "" {
		return fmt.Errorf("model is required for openai provider")
	}

	if opts.Timeout < 0 {
		return fmt.Errorf("openai timeout must be positive")
	}
	switch opts.ReasoningEffort {
	case "", "none":
	default:
		return fmt.Errorf("openai reasoning_effort currently supports only none")
	}
	return nil
}

// Name returns the configured model identifier.
func (m *OpenAIModel) Name() string { return m.inner.Name() }

// Capabilities reports the features supported by the ADK adapter.
func (m *OpenAIModel) Capabilities() model.Capabilities { return m.inner.Capabilities() }

// GenerateContent keeps provider aliases out of ADK tool dispatch and session history.
func (m *OpenAIModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	wire, names := aliasRequest(req)
	return func(yield func(*model.LLMResponse, error) bool) {
		for resp, err := range m.inner.GenerateContent(ctx, wire, stream) {
			if resp != nil && resp.Content != nil {
				for _, p := range resp.Content.Parts {
					if p != nil && p.FunctionCall != nil {
						if original, ok := names[p.FunctionCall.Name]; ok {
							p.FunctionCall.Name = original
						}
					}
				}
			}
			if !yield(resp, err) {
				return
			}
		}
	}
}

// RunHTTPOptions preserves ADK's provider-specific request filtering.
func (m *OpenAIModel) RunHTTPOptions(opts *genai.HTTPOptions) *genai.HTTPOptions {
	if f, ok := m.inner.(model.RunHTTPOptionsFilter); ok {
		return f.RunHTTPOptions(opts)
	}
	return opts
}

// RunLabels preserves ADK's provider-specific label filtering.
func (m *OpenAIModel) RunLabels(labels map[string]string) map[string]string {
	if f, ok := m.inner.(model.RunLabelsFilter); ok {
		return f.RunLabels(labels)
	}
	return labels
}
