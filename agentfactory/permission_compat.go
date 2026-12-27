package agentfactory

import (
	"context"
	"strings"

	acpv2 "github.com/metalagman/go-adk-acpagent/v2"
	"github.com/metalagman/go-adk-acpagent/v3"
)

// WithPermissionHandler configures an ACP v2 permission callback for all built
// agents. New callers can use WithPermissionHandlerV3 directly.
func WithPermissionHandler(handler acpv2.PermissionHandler) Option {
	if handler == nil {
		return WithPermissionHandlerV3(nil)
	}
	return WithPermissionHandlerV3(func(ctx context.Context, req acpagent.PermissionRequest) (acpagent.PermissionDecision, error) {
		decision, err := handler(ctx, permissionRequestV2(req))
		if err != nil {
			return acpagent.PermissionDecision{}, err
		}
		// Check against the original choices, not the callback's mutable copy.
		id := strings.TrimSpace(decision.OptionID)
		if !decision.Canceled && id != "" {
			for _, option := range req.Options {
				if id == option.ID {
					return acpagent.PermissionDecision{OptionID: id}, nil
				}
			}
		}
		return acpagent.PermissionDecision{Canceled: true}, nil
	})
}

// WithPermissionHandlerV3 configures an ACP v3 permission callback for all built
// agents. Passing nil restores the ACP client's default rejection behavior.
func WithPermissionHandlerV3(handler acpagent.PermissionHandler) Option {
	return func(f *Factory) {
		f.permissionHandler = handler
	}
}

func permissionRequestV2(req acpagent.PermissionRequest) acpv2.PermissionRequest {
	tool := req.ToolCall
	out := acpv2.PermissionRequest{
		ToolCall: acpv2.PermissionToolCall{
			ID:       tool.ID,
			Title:    tool.Title,
			Kind:     tool.Kind,
			RawInput: tool.RawInput,
		},
	}
	if req.Options != nil {
		out.Options = make([]acpv2.PermissionOption, len(req.Options))
		for i, opt := range req.Options {
			out.Options[i] = acpv2.PermissionOption{
				ID:   opt.ID,
				Name: opt.Name,
				Kind: acpv2.PermissionOptionKind(opt.Kind),
			}
		}
	}
	if tool.Locations != nil {
		out.ToolCall.Locations = make([]acpv2.PermissionLocation, len(tool.Locations))
		for i, location := range tool.Locations {
			out.ToolCall.Locations[i] = acpv2.PermissionLocation(location)
		}
	}
	if tool.Content != nil {
		out.ToolCall.Content = make([]acpv2.PermissionContent, len(tool.Content))
		for i, item := range tool.Content {
			out.ToolCall.Content[i] = acpv2.PermissionContent{
				Kind:       acpv2.PermissionContentKind(item.Kind),
				Text:       item.Text,
				Path:       item.Path,
				OldText:    item.OldText,
				NewText:    item.NewText,
				TerminalID: item.TerminalID,
			}
		}
	}
	return out
}
