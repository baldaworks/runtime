package hostedagent

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

var validOpenAIFuncNameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// Reserve valid names before assigning aliases, including names of tools
// that only occur in history. Never mutate shared declarations or events.
func aliasRequest(req *model.LLMRequest) (*model.LLMRequest, map[string]string) {
	if req == nil {
		return nil, nil
	}
	reserved := openAIReservedFunctionNames(req.Config)
	for _, c := range req.Contents {
		if c == nil {
			continue
		}
		for _, p := range c.Parts {
			if p != nil && p.FunctionCall != nil && isValidOpenAIFuncName(p.FunctionCall.Name) {
				reserved[p.FunctionCall.Name] = struct{}{}
			}
		}
	}
	aliases := make(map[string]string)
	alias := func(name string) string {
		if name == "" || isValidOpenAIFuncName(name) {
			return name
		}
		a := stableOpenAIFunctionAlias(name, aliases, reserved)
		aliases[a] = name
		return a
	}
	out := *req
	if req.Config != nil {
		cfg := *req.Config
		cfg.Tools = nil
		seen := make(map[string]bool)
		for _, tool := range req.Config.Tools {
			if tool == nil {
				continue
			}
			t := *tool
			t.FunctionDeclarations = nil
			for _, decl := range tool.FunctionDeclarations {
				if decl == nil || seen[decl.Name] {
					continue
				}
				seen[decl.Name] = true
				d := *decl
				d.Name = alias(d.Name)
				t.FunctionDeclarations = append(t.FunctionDeclarations, &d)
			}
			if len(tool.FunctionDeclarations) > 0 && len(t.FunctionDeclarations) == 0 {
				continue
			}
			cfg.Tools = append(cfg.Tools, &t)
		}
		if cfg.ToolConfig != nil && cfg.ToolConfig.FunctionCallingConfig != nil {
			tc := *cfg.ToolConfig
			fc := *tc.FunctionCallingConfig
			fc.AllowedFunctionNames = slices.Clone(fc.AllowedFunctionNames)
			for i, n := range fc.AllowedFunctionNames {
				fc.AllowedFunctionNames[i] = alias(n)
			}
			tc.FunctionCallingConfig = &fc
			cfg.ToolConfig = &tc
		}
		out.Config = &cfg
	}
	out.Contents = slices.Clone(req.Contents)
	for i, c := range req.Contents {
		if c == nil {
			continue
		}
		for j, p := range c.Parts {
			if p == nil || p.FunctionCall == nil || isValidOpenAIFuncName(p.FunctionCall.Name) {
				continue
			}
			if out.Contents[i] == c {
				content := *c
				content.Parts = slices.Clone(c.Parts)
				out.Contents[i] = &content
			}
			part := *p
			call := *p.FunctionCall
			call.Name = alias(call.Name)
			part.FunctionCall = &call
			out.Contents[i].Parts[j] = &part
		}
	}
	return &out, aliases
}

func openAIReservedFunctionNames(cfg *genai.GenerateContentConfig) map[string]struct{} {
	reserved := make(map[string]struct{})
	if cfg == nil {
		return reserved
	}
	for _, tool := range cfg.Tools {
		if tool == nil {
			continue
		}
		for _, declaration := range tool.FunctionDeclarations {
			if declaration != nil && isValidOpenAIFuncName(declaration.Name) {
				reserved[declaration.Name] = struct{}{}
			}
		}
	}
	return reserved
}

func stableOpenAIFunctionAlias(runtimeName string, aliases map[string]string, reservedNames map[string]struct{}) string {
	for salt := 0; ; salt++ {
		seed := runtimeName
		if salt > 0 {
			seed = fmt.Sprintf("%s#%d", runtimeName, salt)
		}
		digest := sha256.Sum256([]byte(seed))
		candidate := fmt.Sprintf("runtime_tool_%x", digest[:12])
		_, reserved := reservedNames[candidate]
		if !reserved {
			if mappedRuntimeName, exists := aliases[candidate]; !exists || mappedRuntimeName == runtimeName {
				return candidate
			}
		}
	}
}

func isValidOpenAIFuncName(name string) bool {
	return validOpenAIFuncNameRe.MatchString(name)
}
