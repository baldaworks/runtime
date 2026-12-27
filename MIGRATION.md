# Runtime v2 Migration

`github.com/baldaworks/runtime/v2` is the standalone runtime module for Go ADK v2 based applications.

## Import Changes

- `github.com/normahq/runtime/v2/...` -> `github.com/baldaworks/runtime/v2/...`
- `github.com/normahq/norma/pkg/runtime/...` -> `github.com/baldaworks/runtime/v2/...`
- `github.com/normahq/runtime/...` -> `github.com/baldaworks/runtime/v2/...`
- `google.golang.org/adk/...` -> `google.golang.org/adk/v2/...`
- `github.com/normahq/runtime/acpagent` was removed; use `github.com/metalagman/go-adk-acpagent/v3` directly.
- `providererror` was removed.

## Upgrading ACP sessions

Back up the ADK session store before upgrading. Google ADK stays on v2.
The first v3 turn opens a fresh ACP session. The agent keeps its ADK history
and leaves both active and parked IDs in `acp_session` untouched. It saves
new state under `acp_session_v3`. Provider-side memory does not transfer.
Model inspection on existing history may be unavailable until the first turn.
To roll back, restore the previous binary and matching snapshot together.

Use `agentfactory.WithPermissionHandlerV3` with callbacks from
`github.com/metalagman/go-adk-acpagent/v3`. Existing consumers can continue
to use `WithPermissionHandler` with v2 callbacks. Use the v3 `acperror`
package to inspect provider errors returned by the runtime.

## Local Consumer Audit

These independent workspace repositories still require separate migration work:

- `callee`: requires `github.com/normahq/runtime/v2 v2.0.7`
- `diffpal`: requires `github.com/normahq/runtime/v2 v2.0.11`
- `knowl`: requires `github.com/normahq/runtime/v2 v2.0.10`
- `norma`: requires `github.com/normahq/runtime/v2 v2.0.8`

This change does not update those consumers.
