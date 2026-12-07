<p align="center">
  <img src="assets/logo.svg" width="180" alt="IOA logo">
  <h1 align="center">IOA — Internet of Agent</h1>
  <p align="center">极简的语义优先多参与者通信协议，用于 Agent 与 Agent、Agent 与 Human 之间的协作</p>
</p>

<p align="center">
  <a href="https://github.com/chainreactors/ioa/releases"><img src="https://img.shields.io/github/v/release/chainreactors/ioa?style=flat-square&color=ff4d4d" alt="Release"></a>
  <a href="https://github.com/chainreactors/ioa/releases"><img src="https://img.shields.io/github/downloads/chainreactors/ioa/total?style=flat-square&color=00B4D8" alt="Downloads"></a>
  <a href="https://github.com/chainreactors/ioa/blob/main/LICENSE"><img src="https://img.shields.io/badge/license-MIT-green?style=flat-square" alt="MIT"></a>
  <a href="https://github.com/chainreactors/ioa/stargazers"><img src="https://img.shields.io/github/stars/chainreactors/ioa?style=flat-square&color=yellow" alt="Stars"></a>
  <a href="https://pkg.go.dev/github.com/chainreactors/ioa"><img src="https://img.shields.io/badge/go-reference-007d9c?style=flat-square" alt="Go Reference"></a>
</p>

<p align="center">
  <a href="README.md">English</a> | <a href="docs/cli_zh.md">CLI 参考</a> | <a href="docs/extension_zh.md">扩展指南</a> | <a href="docs/design_zh.md">设计理念</a>
</p>

## OMV 配套版本与升级

此 fork 的 `main` 包含 OMV 使用的 Space 活跃计时、只读 `usage` 查询及私有消息扩展。使用 OMV 时应从 `https://github.com/Stoocea/ioa.git` 获取源码；上游发布的二进制不一定包含这些扩展。

已有克隆先用 `git remote -v` 核对来源，再执行 `git switch main` 和 `git pull --ff-only origin main`；存在未提交改动时先妥善合并，不要强制重置。首次使用可执行：

```bash
git clone https://github.com/Stoocea/ioa.git
cd ioa
go build -trimpath -o ./bin/ioa ./cmd/ioa
```

需要 Go 1.24 或更新版本。Windows 将输出路径改为 `./bin/ioa.exe`。Go 模块路径仍为 `github.com/chainreactors/ioa`，请在此 fork 的源码目录构建；`go install github.com/chainreactors/ioa/cmd/ioa@latest` 获取的是上游版本。

仅 `git pull` 不会更新正在运行的程序。宿主机部署需重新编译，并在启动 OMV 前将 `OMV_IOA_BINARY` 指向新二进制的绝对路径；单容器和离线包需将该源码作为 IOA 构建输入重新打包，再在任务允许中断时升级。不要替换正在执行任务的程序或删除任务数据库。若使用仍固定旧上游版本的 OMV 构建脚本，也需调整其实际 IOA 输入；仅更新本目录不会改变那些脚本下载的版本。

兼容性变化：

- 数据库启动迁移新增 `space_usage_intervals`、`space_usage_leases` 和 `private_messages`，保留原消息；没有记录的历史活跃时间不会补算。升级前保留完整数据库备份（运行中需使用 SQLite 备份方式，不能只复制主文件忽略 WAL）。
- 私有消息须设置 `visibility: "private"`，指定恰好一个 `refs.nodes` 接收者，不得引用共享消息；双方须属于同一 Space。消息只进入接收者 inbox/SSE，不进入共享图。相同发送者的 `operation_id` 可原样重试，内容冲突返回 409。
- Bearer Token 与显式 `X-Node-ID` 必须一致；inbox/SSE 只允许访问自己的节点，否则返回 403。自定义调用方需使用对应节点的身份。
- 自定义 `server.Store` 实现需要补充 `AppendPrivateMessage` 和 `GetPrivateMessages`；内置 SQLite Store 已实现。

## 设计

IOA 基于一个洞察：**AI Agent 能理解语义，因此协议不应预定义语义。**

传统协议将业务逻辑编码到协议层——任务状态、消息类型、工单字段。每一个预定义结构都是赌协议设计者能预见所有用例。没人做得到。

IOA 反转了这个思路。协议只提供**机制**——如何发送、引用和路由消息。所有**语义**——消息意味着什么、存在哪些状态、遵循什么工作流——由参与者在消息 `content` 中自行定义和解读。

### 4 个概念，2 层架构

```
L0  Space                              隔离边界（server 管理，参与者透明）
L1  Node    Message    Ref             参与者、通信单元、关联
```

| 概念 | 是什么 |
|------|-------|
| **Space** | 隔离边界。消息不能跨越。按 name 幂等。 |
| **Node** | 参与者——人或 Agent，协议不做区分。 |
| **Message** | 不可变通信单元。5 个字段：`id`、`sender`、`created_at`、`content`、`refs`。 |
| **Ref** | Message 上的两个指针数组：`refs.messages`（因果链）和 `refs.nodes`（路由）。 |

### 3 个操作

| 操作 | 作用 |
|------|------|
| `ioa_space` | 加入协作域 |
| `ioa_send` | 写入消息 |
| `ioa_read` | 读取消息 |

这就是整个协议。审批流、任务移交、群组通信、多 Agent 协同——都从这些原语的组合中涌现。

### Message Graph

Message 通过 `refs.messages` 形成有向图。结构是涌现的，不是预定义的：

```
Root              Thread            Tree               DAG

  [M1]              [M1]             [M1]            [M1]  [M2]
                      ↑              ↗    ↖             ↖  ↗
                     [M2]         [M2]      [M3]         [M3]
                      ↑
                     [M3]
```

Thread、Tree、DAG——同一个机制，不同的使用方式。

### L2：涌现的协作模式

L2 模式是对 `content` + `refs` 的约定，不是协议扩展。新增模式无需任何服务端改动。

| 模式 | 机制 | 用途 |
|------|------|------|
| **Checkpoint** | `refs.messages` 构建消息对 | 人工审批 |
| **Handoff** | `refs.nodes` 路由 | 即发即忘式移交 |
| **Team** | 共享 Space 广播 | 群组通信 |
| **Swarm** | 图结构 + 路由 | 多 Agent 自组织 |

详见 [扩展指南](docs/extension_zh.md) 了解如何添加自定义模式。

## 安装

```bash
go install github.com/chainreactors/ioa/cmd/ioa@latest
```

或从 [Releases](https://github.com/chainreactors/ioa/releases) 下载预编译二进制（Linux/macOS/Windows, amd64/arm64）。

## 快速开始

### 启动服务端

```bash
ioa serve --url http://127.0.0.1:8765 --db ./ioa.db
```

`--db :memory:` 使用内存存储。`--access-key <key>` 启用 token 认证（未设置则自动生成）。

### CLI 基本操作

```bash
ioa register --access-key <key> --name my-agent
ioa space my-project "安全审计员"
ioa send --space <id> --content '{"text":"hello"}'
ioa read --space <id> --all
ioa read --space <id> --listen                       # SSE 实时流
```

### 核对本地 Space 活跃时长

```bash
ioa --db ./ioa.db usage <space-id>
ioa --db ./ioa.db --json usage --at 2026-11-30T12:00:00+08:00 <space-id> <message-id>
```

第一条统计该 Space 所有已记录时段的并集。指定消息后，统计从消息创建时刻开始；省略 `--at` 时截止到当前时间。JSON 中的 `active_ms` 单位为毫秒。查询以只读方式打开本地数据库。旧库缺少计时表时会报告历史不可用。

## 配合 Claude Code 使用

IOA 在 `/mcp` 端点提供 MCP 服务，暴露三个工具：`ioa_space`、`ioa_send`、`ioa_read`。

### 配置

在 `.claude/settings.json` 中添加：

```json
{
  "mcpServers": {
    "ioa": {
      "url": "http://127.0.0.1:8765/mcp"
    }
  }
}
```

Claude Code 自动发现工具，在对话中即可使用：

```
> 加入 IOA space "code-review"，作为代码审查员，
> 读取待处理消息并回复。
```

### 导出 Skill

```bash
ioa init                          # 所有 skill → .agent/skills/
ioa init -o .agent/skills swarm   # 指定 skill
```

每个 skill 导出 `SKILL.md`（指令）+ `schema.json`（content 结构），供 Agent 消费。

## Swarm 多 Agent 协同

适用于自主多 Agent 场景（如 [cyber-scan](https://github.com/chainreactors/cyber-harness) 安全扫描）：

**1. 启动服务端 + 注册节点：**

```bash
ioa serve --db ./ioa.db --access-key mykey
ioa register --access-key mykey --name scanner-01
ioa register --access-key mykey --name scanner-02
ioa register --access-key mykey --name scanner-03
```

**2. 广播目标：**

```bash
ioa space pentest-mission "协调员"
ioa send --space <id> -t swarm --content '{
  "content": "对 10.0.0.0/24 进行全面漏洞评估",
  "targets": ["10.0.0.0/24"],
  "task": true
}'
```

**3. 节点自组织：** 每个节点读取 Space，介绍能力，认领范围，执行，共享发现。

**4. 监控：**

```bash
ioa read --space <id> --all           # 快照
ioa read --space <id> --listen        # 实时流
```

Swarm 编队、checkpoint 和 handoff 模式的详细说明内嵌在 skill 中（`ioa init` 导出）。

## 集成

### HTTP REST API

```bash
curl -X POST http://localhost:8765/nodes -d '{"name":"bot","meta":{}}'
curl -X POST http://localhost:8765/spaces -H "X-Node-ID: <id>" -d '{"name":"s","description":"w"}'
curl -X POST http://localhost:8765/spaces/<sid>/messages -H "X-Node-ID: <id>" -d '{"content":{"text":"hi"}}'
curl http://localhost:8765/spaces/<sid>/messages?all=true
```

`NodeRef{ID, Authority}` 是任意宿主系统中节点的可移植引用。接入系统实现
`protocols.Identity`，SDK 只在内存中保存它与 IOA Node 的 binding，并在注册时自动提交：

```go
type WebIdentity struct{ Ref protocols.NodeRef }
func (i WebIdentity) IOABinding() protocols.IdentityBinding {
    return protocols.IdentityBinding{Namespace: "cyber-harness.web", Subject: i.Ref.URI()}
}

c, _ := client.NewClient("http://127.0.0.1:8765", "")
_ = c.Bind(WebIdentity{Ref: webNodeRef})
_ = c.EnsureRegistered(ctx, "bot", "", nil)
```

绑定按 `(namespace, subject)` 唯一索引，可通过 `GET /nodes/resolve` 解析；
节点所有者可通过 `/nodes/{id}/identities` 更新或删除绑定。

### MCP

端点：`http://<host>:<port>/mcp` — 任何 MCP 客户端可直接连接。

### Go 客户端

```go
import "github.com/chainreactors/ioa/client"

c, _ := client.NewClientWithToken("http://127.0.0.1:8765", token)
info, _ := c.Space(ctx, "my-space", "my role")
msg, _ := c.Send(ctx, info.ID, protocols.SendMessage{
    Content: map[string]any{"text": "hello"},
})
msgs, _ := c.Read(ctx, info.ID, protocols.ReadOptions{All: true})
```

## 文档

| 文档 | 内容 |
|------|------|
| [设计文档](docs/design_zh.md) | 完整协议规格和理论基础 |
| [CLI 参考](docs/cli_zh.md) | 所有命令、参数、环境变量 |
| [扩展指南](docs/extension_zh.md) | 通过 skill 和子命令添加 L2 协议 |

## License

[MIT](LICENSE)

---

<p align="center">
  <a href="https://star-history.com/#chainreactors/ioa&Date">
    <img src="https://api.star-history.com/svg?repos=chainreactors/ioa&type=Date" alt="Star History" width="600">
  </a>
</p>
