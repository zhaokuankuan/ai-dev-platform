![需求规划、代码开发与测试交付](docs/screenshots/readme/cover.svg)

# AI Dev Platform · 自托管 AI 自动化开发平台

<p align="center">
  <strong>简体中文</strong> · <a href="README.en.md">English — Self-hosted AI coding agent orchestration</a>
</p>

AI Dev Platform 把**需求管理、AI 编程助手调度、代码审查和自动化测试**放在同一个工作台。团队可以从需求看板发起开发任务，让执行节点调用 **Codex CLI** 或 **Claude Code**，再对照需求检查 Git 差异和测试报告。

例如，前后端可以在独立的 Git worktree 中并行开发，联调任务等两边完成后再启动。需要人工介入时，可以在浏览器里通过 WebTerm 接管终端。

<p align="center">
  <a href="#从需求到交付">工作流与集成</a> &ensp;·&ensp; <a href="#本地启动">本地启动</a> &ensp;·&ensp; <a href="#接入执行节点">接入节点</a> &ensp;·&ensp; <a href="#开发与测试">开发测试</a> &ensp;·&ensp; <a href="#平台开发成果">开发成果</a>
</p>

![需求看板上的五条示例需求，需求 4 被开发中的需求 2 阻塞](docs/screenshots/readme/board.png)

> [!TIP]
> **第一次体验？** 按[本地启动](#本地启动)运行 Web 和 Go 服务，就能[体验示例项目](#体验示例项目)，无需接入模型、执行节点或独立数据库。

## 平台开发成果

### 星桥器材室 · 共享设备预约与借还系统

这是用本平台开发的独立应用。员工按时段预约设备，管理员核对机身编号后办理领用和归还。

![设备列表中两台同型号相机均在库，只有 CAM-001 在所选时段可预约](docs/screenshots/equipment-booking/catalog.png)

<p align="center"><sub>两台相机都在库，但 10:00–12:00 只有 CAM-001 可预约。截图使用本地演示数据和测试时钟。</sub></p>

| 员工端 · 预约设备 | 管理端 · 现场交接 |
| :--- | :--- |
| **查看档期**　选上午的空档，填写拍摄用途。 | **办理领用**　五笔订单中有两笔已到领用时间。 |
| [![员工查看档期并预约相机](docs/screenshots/equipment-booking/booking.png)](docs/screenshots/equipment-booking/booking.png) | [![管理员在今日工作台查看待领订单](docs/screenshots/equipment-booking/desk.png)](docs/screenshots/equipment-booking/desk.png) |
| **预约冲突**　改期时保留已填的用途。 | **交接核验**　机身编号不符时拒绝交接。 |
| [![另一名员工提交重叠时段后收到冲突提示](docs/screenshots/equipment-booking/conflict.png)](docs/screenshots/equipment-booking/conflict.png) | [![机身编号与预约设备不符，系统拒绝交接](docs/screenshots/equipment-booking/mismatch.png)](docs/screenshots/equipment-booking/mismatch.png) |

<details>
<summary><strong>交接记录</strong>　09:36 预约 → 10:05 领用 → 11:48 归还</summary>

订单指定 `CAM-001`，输入 `CAM-002` 时系统拒绝交接。管理员核对正确的机身编号后办理领用。归还后，员工可在订单中查看每次交接的时间和经办人。

![已归还的相机订单与交接时间线](docs/screenshots/equipment-booking/history.png)

</details>

## 本地启动

**准备环境**　Git、Go 1.23 或更高版本、Node.js 和 pnpm。首次构建需要下载依赖或使用已有缓存。

以下步骤已在 Windows 上使用 Go 1.23.8、Node.js 24 和 pnpm 10 验证。

### 1. 获取项目并构建前端

```sh
git clone https://github.com/zhaokuankuan/ai-dev-platform.git
cd ai-dev-platform/web
pnpm install --frozen-lockfile
pnpm run build
```

### 2. 启动服务

在同一终端继续执行。

```sh
cd ../server
go run ./cmd/server -addr 127.0.0.1:8080
```

打开 [本地工作台](http://127.0.0.1:8080)。访问 [健康检查](http://127.0.0.1:8080/api/ping) 时，返回的 JSON 应包含 `"pong": true`。

<details>
<summary><strong>健康检查正常，首页却提示缺少静态资源？</strong></summary>

服务端相对当前工作目录查找 `../web/dist`。请确认 `web/dist/index.html` 已生成，并从 `server/` 目录启动服务。默认 SQLite 数据库位于 `server/data/platform.db`。

</details>

### 3. 首次登录

新数据库会创建初始管理员。在本地[账号初始化代码](server/internal/store/seed.go#L233-L254)中查看 `Username` 和传给 `GenerateFromPassword` 的初始值。登录后点击右上角头像，进入 **账号与系统设置 → 个人账号 → 修改登录密码**。

> [!WARNING]
> **首次启动请仅允许本机访问。** 默认安装使用固定的初始管理员密码，并允许注册。向其他人开放前，请修改密码、检查注册策略和项目权限，并配置 HTTPS。关闭示例数据仍会创建初始管理员。

## 体验示例项目

首次启动后，打开 **平台自举示例项目**。下方截图由 Playwright 无头浏览器在本地采集，当前界面以中文为主。

1. **查找阻塞项**　在「需求看板」勾选「隐藏空列」。需求 `#4` 正在等待 `#2`，切换到「开发甘特图」可对照工期和进度。
2. **建立项目文档**　在「全景需求规划」选中示例项目，点击「初始化 5 大标准 PRD 章节」。这会写入当前项目。打开章节可查看修订历史和「自动注入 AI 上下文」开关。
3. **查看测试记录**　从「项目管理」进入工作台，切换到「质量与自测」，依次查看用例、夹具和执行报告。首次运行测试前，执行记录为空。

<details>
<summary><strong>开发甘特图</strong>　查看五条需求的工期和进度</summary>

![开发甘特图中需求 2 已完成 45%，需求 4 尚未开始](docs/screenshots/readme/timeline.png)

</details>

<details>
<summary><strong>全景需求规划</strong>　查看初始化后的 PRD</summary>

![左侧选择 PRD 章节，右侧编辑正文、查看历史或拆解需求](docs/screenshots/readme/prd.png)

</details>

## 从需求到交付

| 阶段 | 团队可以做什么 |
| :--- | :--- |
| **讨论与规划** | 用 SmartChat 整理需求草稿，导入 Word 或 Markdown 文档，维护 PRD 和史诗里程碑，拆解带前置依赖的子需求。 |
| **开发与审查** | 绑定本机代码目录，调度 Agent，通过 Git worktree 隔离并行任务。在 WebTerm 查看终端或人工接管，验收前检查 Git Diff。 |
| **测试与发布** | 管理 API、单元测试、Playwright E2E 和人工用例，查看报告与截图。按项目配置冒烟测试、质量门禁、多环境发布和回滚。 |
| **权限与集成** | 配置全局与项目角色，查看操作审计和模型用量。可选接入 MCP、飞书或钉钉。 |

## 接入执行节点

> [!IMPORTANT]
> Agent 会在所在机器上操作文件、执行命令。建议使用低权限账号和专用测试仓库，先检查工作流模板、CLI 和目标目录。示例项目的远程 Git 地址是占位地址。

**生成对接码**　打开「AI 执行与节点 → 节点与规则中心 → 对接码与安装指引」，生成一次性对接码。

**启动 Agent**　在同一台机器另开终端，从仓库根目录执行以下命令，将占位符替换为对接码。

```sh
cd agent
go run ./cmd/agent -server http://127.0.0.1:8080 -enroll "<ENROLL_CODE>"
```

**绑定工作区**　确认「执行节点」显示在线后，在项目工作台的「工作区与仓库」绑定本机目录。设备状态默认保存在用户主目录的 `.aidev-agent/`，复用该目录启动时可省略 `-enroll`。

**配置模型**　在「模型接入」配置服务，或在执行节点安装并配置工作流所选的 CLI。跨机器部署时，使用节点可访问的 HTTPS 服务地址。

## 配置

本地体验可以使用默认值。需要调整时，参考 [配置示例](server/config.example.yaml) 创建 `server/config.yaml`，或使用 `-config` 指定路径。环境变量的处理见 [config.go](server/internal/config/config.go)。

| 配置项与环境变量 | 默认值与说明 |
| :--- | :--- |
| `server.addr`<br>`AIDEV_ADDR` | 默认监听 `:8080`，命令行 `-addr` 优先。 |
| `server.web_dist_dir`<br>`AIDEV_WEB_DIST` | 前端构建目录，默认 `../web/dist`。 |
| `server.seed_demo`<br>`AIDEV_SEED_DEMO` | 首次启动前设为 `false` 可跳过示例项目，已有数据会保留。 |
| `database.driver`<br>`AIDEV_DB_DRIVER` | 默认使用 SQLite WAL，也可配置 PostgreSQL 或 MySQL。 |
| `database.dsn`<br>`AIDEV_DB_DSN` | 数据库连接串，默认使用 `./data/platform.db`。 |
| `upload.dir`<br>`AIDEV_UPLOAD_DIR` | 附件目录，默认 `./data/uploads`。 |

> [!CAUTION]
> 服务端会把数据库连接串打印到启动输出中，分享日志前请脱敏。请将本地配置、数据库、上传文件和 Agent 状态目录排除在版本控制之外。

## 开发与测试

### 本地开发

- [web/](web/)　React 18、TypeScript、Vite 和 Semi Design。保持后端运行，在 `web/` 执行 `pnpm run dev`，访问 [Vite 开发服务器](http://localhost:5173)。`/api` 和 `/mcp` 代理到 `127.0.0.1:8080`。
- [server/](server/)　Go API、工作流调度和前端静态文件服务。
- [agent/](agent/)　独立的 Go 模块，负责终端、Git 和测试执行。

### 运行测试与构建

从仓库根目录运行以下命令。

```sh
cd server
go test ./...
cd ../agent
go test ./...
cd ../web
pnpm run build
```

<details>
<summary><strong>Windows 排障</strong>　PowerShell 模板语法测试提示引号未闭合</summary>

将当前终端的输入和输出编码切换为 UTF-8，再运行测试。

```powershell
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
```

</details>

## 更多文档

[快速使用手册](docs/quick_start_manual.md) · [PRD 与史诗规划](docs/planning_prd_epic_guide.md) · [质量与测试中心](docs/qa_center_guide.md) · [早期架构与路线图](docs/architecture_and_roadmap.md)
