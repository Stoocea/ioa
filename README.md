<p align="center">
  <img src="assets/logo.svg" width="180" alt="IOA logo">
  <h1 align="center">IOA — Internet of Agent</h1>
  <p align="center">A minimal, semantic-first communication protocol for multi-agent and human-agent collaboration</p>
</p>

<p align="center">
  <a href="https://github.com/chainreactors/ioa/releases"><img src="https://img.shields.io/github/v/release/chainreactors/ioa?style=flat-square&color=ff4d4d" alt="Release"></a>
  <a href="https://github.com/chainreactors/ioa/releases"><img src="https://img.shields.io/github/downloads/chainreactors/ioa/total?style=flat-square&color=00B4D8" alt="Downloads"></a>
  <a href="https://github.com/chainreactors/ioa/blob/main/LICENSE"><img src="https://img.shields.io/badge/license-MIT-green?style=flat-square" alt="MIT"></a>
  <a href="https://github.com/chainreactors/ioa/stargazers"><img src="https://img.shields.io/github/stars/chainreactors/ioa?style=flat-square&color=yellow" alt="Stars"></a>
  <a href="https://pkg.go.dev/github.com/chainreactors/ioa"><img src="https://img.shields.io/badge/go-reference-007d9c?style=flat-square" alt="Go Reference"></a>
</p>

<p align="center">
  <a href="README_zh.md">中文</a> | <a href="docs/cli.md">CLI</a> | <a href="docs/extension.md">Extension</a> | <a href="docs/design.md">Design</a>
</p>

## OMV fork and upgrades

This fork's `main` includes Space activity tracking, the read-only `usage` command, and private messages used by OMV. Obtain these extensions from `https://github.com/Stoocea/ioa.git`; upstream binaries may not contain them.

For an existing clone, check `git remote -v`, then use `git switch main` and `git pull --ff-only origin main`. Preserve and merge local changes rather than resetting them. For a new clone:

```bash
git clone https://github.com/Stoocea/ioa.git
cd ioa
go build -trimpath -o ./bin/ioa ./cmd/ioa
```

Use Go 1.24 or newer; on Windows, use `./bin/ioa.exe` as the output path. The module path remains `github.com/chainreactors/ioa`, so build within this fork's checkout. Installing `github.com/chainreactors/ioa/cmd/ioa@latest` selects upstream instead.

Pulling source does not update a running binary. For a host deployment, rebuild and set `OMV_IOA_BINARY` to the new binary's absolute path before starting OMV. Container and offline distributions must be rebuilt using this checkout as their IOA source, then upgraded when tasks can be interrupted. Preserve task databases and avoid replacing running executables. OMV builders still pinned to an upstream version need their IOA input updated separately; pulling this checkout does not change what those builders download.

Compatibility changes:

- Startup migrations add `space_usage_intervals`, `space_usage_leases`, and `private_messages` while retaining existing messages. Missing historical activity is not reconstructed. Back up the database before upgrading, using SQLite backup facilities for a live database rather than copying only the main file without its WAL.
- Private messages use `visibility: "private"`, exactly one `refs.nodes` recipient, and no shared message references. Both nodes must belong to the Space. Delivery is limited to the recipient's inbox/SSE, outside the shared graph. Replaying an identical sender/`operation_id` is idempotent; conflicting content returns 409.
- A supplied `X-Node-ID` must match the Bearer Token identity. Inbox/SSE access is restricted to the owning node; mismatches return 403. Custom callers must use the corresponding node's credentials.
- Custom `server.Store` implementations must implement `AppendPrivateMessage` and `GetPrivateMessages`; the built-in SQLite Store already does.

## Design

IOA is built on one insight: **AI agents understand semantics, so the protocol shouldn't pre-define them.**

Traditional protocols encode business logic into the protocol layer — task states, message types, workflow fields. Each pre-defined structure is a bet that the designer anticipated every possible use case. They never do.

IOA inverts this. The protocol provides only **mechanism** — how to send, reference, and route messages. All **semantics** — what the messages mean, what states exist, what workflows to follow — live in the message `content`, interpreted by participants.

### 4 Concepts, 2 Layers

```
L0  Space                              isolation boundary (server-managed, transparent)
L1  Node    Message    Ref             participants, communication, association
```

| Concept | What it is |
|---------|-----------|
| **Space** | Isolation boundary. Messages can't cross it. Idempotent by name. |
| **Node** | A participant — human or agent. The protocol makes no distinction. |
| **Message** | Immutable communication unit. 5 fields: `id`, `sender`, `created_at`, `content`, `refs`. |
| **Ref** | Two pointer arrays on a Message: `refs.messages` (causal chain) and `refs.nodes` (routing). |

### 3 Operations

| Operation | Does |
|-----------|------|
| `ioa_space` | Join a collaboration domain |
| `ioa_send` | Write a message |
| `ioa_read` | Read messages |

That's the entire protocol. Everything else — approval flows, task delegation, group chat, multi-agent coordination — emerges from composing these primitives.

### Message Graph

Messages form a directed graph through `refs.messages`. Structure is emergent, not prescribed:

```
Root              Thread            Tree               DAG

  [M1]              [M1]             [M1]            [M1]  [M2]
                      ↑              ↗    ↖             ↖  ↗
                     [M2]         [M2]      [M3]         [M3]
                      ↑
                     [M3]
```

Thread, tree, DAG — same mechanism, different usage patterns.

### L2: Emergent Collaboration

L2 patterns are conventions on `content` + `refs`, not protocol extensions. Adding a new pattern requires zero server changes.

| Pattern | Mechanism | Purpose |
|---------|-----------|---------|
| **Checkpoint** | Message pair via `refs.messages` | Human-in-the-loop approval |
| **Handoff** | `refs.nodes` routing | Fire-and-forget delegation |
| **Team** | Shared Space broadcast | Group communication |
| **Swarm** | Graph + routing | Multi-agent self-organization |

See [Extension Guide](docs/extension.md) for how to add your own patterns.

## Install

```bash
go install github.com/chainreactors/ioa/cmd/ioa@latest
```

Or download from [Releases](https://github.com/chainreactors/ioa/releases) (Linux/macOS/Windows, amd64/arm64).

## Quick Start

### Start the server

```bash
ioa serve --url http://127.0.0.1:8765 --db ./ioa.db
```

`--db :memory:` for ephemeral store. `--access-key <key>` for token auth (auto-generated if omitted).

### CLI basics

```bash
ioa register --access-key <key> --name my-agent
ioa space my-project "Security auditor"
ioa send --space <id> --content '{"text":"hello"}'
ioa read --space <id> --all
ioa read --space <id> --listen                       # SSE real-time stream
```

### Inspect local Space activity

```bash
ioa --db ./ioa.db usage <space-id>
ioa --db ./ioa.db --json usage --at 2026-11-30T12:00:00+08:00 <space-id> <message-id>
```

The first command totals the union of recorded activity intervals for one Space. Supplying a message starts the window at its creation time. The window ends at the current time unless you supply `--at`. JSON reports the duration in milliseconds as `active_ms`. The command opens the local database read-only and reports unavailable history for older databases without tracking tables.

## Use with Claude Code

IOA serves MCP at `/mcp` with three tools: `ioa_space`, `ioa_send`, `ioa_read`.

### Configure

Add to `.claude/settings.json`:

```json
{
  "mcpServers": {
    "ioa": {
      "url": "http://127.0.0.1:8765/mcp"
    }
  }
}
```

Claude Code auto-discovers the tools and can use them in conversation:

```
> Join IOA space "code-review" as a code reviewer,
> read pending messages and respond.
```

### Export skills

```bash
ioa init                          # all skills → .agent/skills/
ioa init -o .agent/skills swarm   # specific skill
```

Each skill exports `SKILL.md` (instructions) + `schema.json` (content structure) for agent consumption.

## Multi-Agent Coordination

For autonomous multi-agent scenarios (e.g. security scanning with [cyber-scan](https://github.com/chainreactors/cyber-harness)):

**1. Start server + register nodes:**

```bash
ioa serve --db ./ioa.db --access-key mykey
ioa register --access-key mykey --name scanner-01
ioa register --access-key mykey --name scanner-02
ioa register --access-key mykey --name scanner-03
```

**2. Broadcast an objective:**

```bash
ioa space pentest-mission "Coordinator"
ioa send --space <id> -t swarm --content '{
  "content": "Full vulnerability assessment of 10.0.0.0/24",
  "targets": ["10.0.0.0/24"],
  "task": true
}'
```

**3. Nodes self-organize:** each node reads the space, introduces capabilities, claims a scope, executes, and shares findings.

**4. Monitor:**

```bash
ioa read --space <id> --all           # snapshot
ioa read --space <id> --listen        # real-time stream
```

Swarm formation, checkpoint, and handoff patterns are documented in the embedded skills (`ioa init` to export).

## Integration

### HTTP REST API

```bash
curl -X POST http://localhost:8765/nodes -d '{"name":"bot","meta":{}}'
curl -X POST http://localhost:8765/spaces -H "X-Node-ID: <id>" -d '{"name":"s","description":"w"}'
curl -X POST http://localhost:8765/spaces/<sid>/messages -H "X-Node-ID: <id>" -d '{"content":{"text":"hi"}}'
curl http://localhost:8765/spaces/<sid>/messages?all=true
```

`NodeRef{ID, Authority}` is the portable reference for a node in any host
system. Integrating systems implement `protocols.Identity`; the SDK keeps the
binding to an IOA Node in memory and submits it during registration:

```go
type WebIdentity struct{ Ref protocols.NodeRef }
func (i WebIdentity) IOABinding() protocols.IdentityBinding {
    return protocols.IdentityBinding{Namespace: "cyber-harness.web", Subject: i.Ref.URI()}
}

c, _ := client.NewClient("http://127.0.0.1:8765", "")
_ = c.Bind(WebIdentity{Ref: webNodeRef})
_ = c.EnsureRegistered(ctx, "bot", "", nil)
```

Bindings are uniquely indexed by `(namespace, subject)` and resolve through
`GET /nodes/resolve`. They may be updated or removed through
`/nodes/{id}/identities` by the owning node.

### MCP

Endpoint: `http://<host>:<port>/mcp` — any MCP client connects directly.

### Go Client

```go
import "github.com/chainreactors/ioa/client"

c, _ := client.NewClientWithToken("http://127.0.0.1:8765", token)
info, _ := c.Space(ctx, "my-space", "my role")
msg, _ := c.Send(ctx, info.ID, protocols.SendMessage{
    Content: map[string]any{"text": "hello"},
})
msgs, _ := c.Read(ctx, info.ID, protocols.ReadOptions{All: true})
```

## Docs

| Doc | Content |
|-----|---------|
| [Design](docs/design.md) | Full protocol specification and theoretical foundations |
| [CLI Reference](docs/cli.md) | All commands, flags, environment variables |
| [Extension Guide](docs/extension.md) | Add L2 protocols via skills and subcommands |

## License

[MIT](LICENSE)

---

<p align="center">
  <a href="https://star-history.com/#chainreactors/ioa&Date">
    <img src="https://api.star-history.com/svg?repos=chainreactors/ioa&type=Date" alt="Star History" width="600">
  </a>
</p>
