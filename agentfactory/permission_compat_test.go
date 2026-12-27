package agentfactory

import (
	"context"
	"errors"
	"testing"

	acpv2 "github.com/metalagman/go-adk-acpagent/v2"
	"github.com/metalagman/go-adk-acpagent/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPermissionHandlerV2Request(t *testing.T) {
	ctx := t.Context()
	line, old := 7, "before"
	input := map[string]any{"position": int64(42)}
	req := acpagent.PermissionRequest{
		ToolCall: acpagent.PermissionToolCall{
			ID: "call", Title: "Edit file", Kind: "edit", RawInput: input,
			Locations: []acpagent.PermissionLocation{{Path: "/file", Line: &line}},
			Content: []acpagent.PermissionContent{
				{Kind: acpagent.PermissionContentKindText, Text: "preview"},
				{Kind: acpagent.PermissionContentKindDiff, Path: "/file", OldText: &old, NewText: "after"},
				{Kind: acpagent.PermissionContentKindTerminal, TerminalID: "term"},
			},
		},
		Options: []acpagent.PermissionOption{
			{ID: "yes", Name: "Allow", Kind: acpagent.PermissionOptionKindAllowOnce},
			{ID: "no", Name: "Deny", Kind: acpagent.PermissionOptionKindRejectAlways},
		},
	}
	want := acpv2.PermissionRequest{
		ToolCall: acpv2.PermissionToolCall{
			ID: "call", Title: "Edit file", Kind: "edit", RawInput: input,
			Locations: []acpv2.PermissionLocation{{Path: "/file", Line: &line}},
			Content: []acpv2.PermissionContent{
				{Kind: acpv2.PermissionContentKindText, Text: "preview"},
				{Kind: acpv2.PermissionContentKindDiff, Path: "/file", OldText: &old, NewText: "after"},
				{Kind: acpv2.PermissionContentKindTerminal, TerminalID: "term"},
			},
		},
		Options: []acpv2.PermissionOption{
			{ID: "yes", Name: "Allow", Kind: acpv2.PermissionOptionKindAllowOnce},
			{ID: "no", Name: "Deny", Kind: acpv2.PermissionOptionKindRejectAlways},
		},
	}
	handler := func(gotCtx context.Context, got acpv2.PermissionRequest) (acpv2.PermissionDecision, error) {
		assert.Equal(t, ctx, gotCtx)
		assert.Equal(t, want, got)
		return acpv2.PermissionDecision{OptionID: "no"}, nil
	}
	f := New(nil, nil, WithPermissionHandler(handler))
	decision, err := f.permissionHandler(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, acpagent.PermissionDecision{OptionID: "no"}, decision)
}

func TestPermissionHandlerV2Decision(t *testing.T) {
	canceled := acpagent.PermissionDecision{Canceled: true}
	failed := errors.New("handler failed")
	for _, tc := range []struct {
		name     string
		decision acpv2.PermissionDecision
		err      error
		want     acpagent.PermissionDecision
	}{
		{"allow", acpv2.PermissionDecision{OptionID: " yes "}, nil, acpagent.PermissionDecision{OptionID: "yes"}},
		{"cancel", acpv2.PermissionDecision{OptionID: "yes", Canceled: true}, nil, canceled},
		{"missing", acpv2.PermissionDecision{}, nil, canceled},
		{"unknown", acpv2.PermissionDecision{OptionID: "other"}, nil, canceled},
		{"error", acpv2.PermissionDecision{OptionID: "yes"}, failed, acpagent.PermissionDecision{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := acpagent.PermissionRequest{
				Options: []acpagent.PermissionOption{{ID: "yes", Kind: acpagent.PermissionOptionKindAllowOnce}},
			}
			handler := func(_ context.Context, got acpv2.PermissionRequest) (acpv2.PermissionDecision, error) {
				got.Options[0].ID = "other"
				return tc.decision, tc.err
			}
			f := New(nil, nil, WithPermissionHandler(handler))
			decision, err := f.permissionHandler(t.Context(), req)
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, tc.want, decision)
			assert.Equal(t, "yes", req.Options[0].ID)
		})
	}
}

func TestPermissionHandlerOptions(t *testing.T) {
	v2 := WithPermissionHandler(func(ctx context.Context, _ acpv2.PermissionRequest) (acpv2.PermissionDecision, error) {
		return acpv2.PermissionDecision{}, ctx.Err()
	})
	v3 := WithPermissionHandlerV3(func(_ context.Context, req acpagent.PermissionRequest) (acpagent.PermissionDecision, error) {
		return acpagent.PermissionDecision{OptionID: req.Options[0].ID}, nil
	})
	req := acpagent.PermissionRequest{Options: []acpagent.PermissionOption{{ID: "selected"}}}
	f := New(nil, nil, v2, v3)
	got, err := f.permissionHandler(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, acpagent.PermissionDecision{OptionID: "selected"}, got)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f = New(nil, nil, v3, v2)
	_, err = f.permissionHandler(ctx, req)
	assert.ErrorIs(t, err, context.Canceled)

	assert.Nil(t, New(nil, nil, v3, WithPermissionHandler(nil)).permissionHandler)
	assert.Nil(t, New(nil, nil, v2, WithPermissionHandlerV3(nil)).permissionHandler)
}
