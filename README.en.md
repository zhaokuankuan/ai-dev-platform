<p align="center">
  <img src="web/public/favicon.svg" width="64" height="64" alt="">
</p>

# AI Dev Platform · Self-hosted AI coding agent orchestration

[简体中文](README.md) · **English**　|　[Quick start](#quick-start) · [Explore the demo](#explore-the-demo) · [Connect an agent](#connect-an-agent) · [Development and tests](#development-and-tests)

AI Dev Platform brings requirements management, **Codex CLI** and **Claude Code** workflows, code review, and automated testing into one workspace. Start with a task on the Kanban board, follow the agent in a web terminal, and compare the Git diff and Playwright test results with the original requirements.

For example, run frontend and backend tasks in separate Git worktrees, then schedule integration testing to start once both tasks finish. [Explore the workflow](#from-planning-to-release) or [connect an agent](#connect-an-agent).

**Just exploring?** The web app and Go server are enough to try the demo. You can browse the board, check the Gantt chart, and create a product requirements document (PRD) without a model provider, an agent, or a separate database server.

![Five sample requirements on the board, from review to completion. Requirement #4 is blocked by #2.](docs/screenshots/readme/board.png)

## Quick start

Install Git, Go 1.23 or later, Node.js, and pnpm. The setup below was tested on Windows with Go 1.23.8, Node.js 24, and pnpm 10. The first build needs network access to dependency registries or a populated local cache.

```sh
git clone https://github.com/zhaokuankuan/ai-dev-platform.git
cd ai-dev-platform/web
pnpm install --frozen-lockfile
pnpm run build
cd ../server
go run ./cmd/server -addr 127.0.0.1:8080
```

1. Open the [local workspace](http://127.0.0.1:8080). The [health check](http://127.0.0.1:8080/api/ping) should return JSON containing `"pong": true`.
2. The server creates an administrator on a fresh database. In your local copy of the [account initializer](server/internal/store/seed.go#L233-L254), find the initial username in `Username` and the initial password passed to `GenerateFromPassword`. Use them to sign in.
3. Click your avatar, then choose **账号与系统设置 → 个人账号 → 修改登录密码** (Settings → Personal account → Change password).

> [!WARNING]
> The default installation uses a fixed initial administrator password and allows registration. Keep the server on loopback during setup. Before granting access to others, change the password, review registration and project permissions, and configure HTTPS. Disabling demo data still creates the initial administrator.

The server resolves `../web/dist` relative to its working directory. The default SQLite file is `server/data/platform.db`. If the health check succeeds but the home page reports missing assets, check that `web/dist/index.html` exists and start the server from `server/`.

## Explore the demo

A fresh database includes a sample project named **平台自举示例项目**. The screenshots show local demo data captured with Playwright in headless mode. The current UI is primarily in Chinese, so this guide includes the labels you will see on screen.

1. **Find a blocker.** On the board (需求看板), enable 隐藏空列 to hide empty columns. Requirement #4 is waiting for #2, which is still in development. Switch to 开发甘特图 to compare their durations and progress.
2. **Create a PRD.** Open planning (全景需求规划), select the demo project, and click 初始化 5 大标准 PRD 章节. This saves five chapters to the selected project. Open a chapter to inspect its revision history and the switch that adds it to the AI context.
3. **Review test results.** Under projects (项目管理), click 进入工作台 and choose 质量与自测. Browse test cases, fixtures, and reports. A fresh project has no run history until you execute a test.

<details>
<summary>View the Gantt chart and the initialized PRD</summary>

**Gantt chart** · In the sample project, #2 is 45% complete and #4 has yet to start.

![Estimated durations and progress for the five sample requirements](docs/screenshots/readme/timeline.png)

**Project planning** · Select a chapter on the left to edit its content, inspect revisions, or break it down into requirements.

![A five-chapter PRD open to product vision and user roles](docs/screenshots/readme/prd.png)

</details>

## From planning to release

| Stage | What you can do |
| --- | --- |
| Discovery and planning | Draft requirements in SmartChat, import Word or Markdown documents, maintain a PRD, and split epics into tasks with dependencies. |
| Development and review | Bind a local repository, schedule agents through workflows, and isolate parallel tasks with Git worktrees. Inspect a terminal in WebTerm, take over a run, and review the Git diff before acceptance. |
| Testing and release | Manage API, unit, Playwright end-to-end, and manual tests. Inspect reports and screenshots. Configure smoke tests, quality gates, deployments, and rollbacks per project. |
| Access and integrations | Manage global and project roles, audit logs, model providers, and usage. Optional integrations include MCP, Feishu, and DingTalk. |

## Connect an agent

An agent operates on files and runs commands on its host. Start with a low-privilege account and a disposable repository. Review the workflow template, CLI, and working directory first. The sample project's remote Git URL is a placeholder.

1. Open **AI 执行与节点 → 节点与规则中心 → 对接码与安装指引** and generate a one-time enrollment code.
2. Open a second terminal on the same machine, starting at the repository root. Replace the placeholder with your enrollment code.

   ```sh
   cd agent
   go run ./cmd/agent -server http://127.0.0.1:8080 -enroll "<ENROLL_CODE>"
   ```

3. Check that the agent is online under 执行节点. In the project workspace, open 工作区与仓库 to bind a local directory. The agent stores its state in `.aidev-agent/` under your home directory. Omit `-enroll` on subsequent starts using the same state directory.
4. For AI features, configure a provider in 模型接入 or install and configure the CLI selected by the workflow on the agent host. For a remote agent, use an HTTPS server address reachable from that host.

## Configuration

The local demo runs with defaults. For custom settings, use the [example configuration](server/config.example.yaml) to create `server/config.yaml`, or pass a path with `-config`. See [config.go](server/internal/config/config.go) for environment overrides.

| Setting | Environment variable | Purpose |
| --- | --- | --- |
| `server.addr` | `AIDEV_ADDR` | Listen address. The `-addr` flag takes precedence. The default is `:8080`. |
| `server.web_dist_dir` | `AIDEV_WEB_DIST` | Built frontend assets. Defaults to `../web/dist`. |
| `server.seed_demo` | `AIDEV_SEED_DEMO` | Set to `false` before first launch to skip the sample project. Existing data is preserved. |
| `database.driver` / `database.dsn` | `AIDEV_DB_DRIVER` / `AIDEV_DB_DSN` | SQLite in WAL mode by default. PostgreSQL and MySQL are also supported. |
| `upload.dir` | `AIDEV_UPLOAD_DIR` | Attachment directory. Defaults to `./data/uploads`. |

Keep local configuration, databases, uploads, and agent state out of version control. The server prints the database connection string at startup. Redact it before sharing logs.

## Development and tests

- [web/](web/) uses React 18, TypeScript, Vite, and Semi Design. With the backend running, run `pnpm run dev` in `web/` and open the [Vite dev server](http://localhost:5173). It proxies `/api` and `/mcp` to `127.0.0.1:8080`.
- [server/](server/) hosts the Go API, workflow scheduler, and static assets. [agent/](agent/) is a separate Go module for terminal sessions, Git operations, and test execution.
- On Windows, if the PowerShell template syntax test reports an unterminated string, switch the current console's input and output to UTF-8 before testing.

```powershell
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
```

Run the following commands from the repository root.

```sh
cd server
go test ./...
cd ../agent
go test ./...
cd ../web
pnpm run build
```

## Further reading

These guides are in Chinese. See the [user manual](docs/quick_start_manual.md), [PRD and epic planning](docs/planning_prd_epic_guide.md), [QA Center](docs/qa_center_guide.md), and [early architecture and roadmap](docs/architecture_and_roadmap.md).
