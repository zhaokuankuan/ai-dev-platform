<p align="center">
  <img src="web/public/favicon.svg" width="64" height="64" alt="">
</p>

# AI 自动化开发平台

**简体中文** · [English](README.en.md)　|　[平台开发成果](#平台开发成果) · [本地启动](#本地启动) · [体验示例项目](#体验示例项目) · [接入执行节点](#接入执行节点) · [开发与测试](#开发与测试)

一个可自托管的研发工作台。团队可以把讨论整理成需求，在同一个项目里规划版本、检查依赖、分配开发任务，再通过执行节点运行代码和测试，查看变更与验收结果。

**只想先看看？** 启动 Web 和 Go 服务即可体验示例项目。浏览看板、查看甘特图和初始化 PRD 都不需要模型服务、执行节点或独立数据库。

![示例项目的流转看板。五条需求分布在待审、开发、测试和完成等阶段，需求 #4 被 #2 阻塞。](docs/screenshots/readme/board.png)

## 平台开发成果

### 星桥器材室 · 共享设备预约与借还系统

这是用本平台开发的独立应用。下面用一笔相机借用订单，展示员工预约、管理员核验和归还记录。截图来自本地运行的应用，使用演示数据和测试时钟。

**两台同型号相机都在库，哪台能借？** 员工查询 10:00–12:00 的档期，发现 `CAM-002` 已有人预约，于是选择 `CAM-001`。

![星桥器材室设备列表，两台微单相机均在库，只有 CAM-001 在所选时段可预约](docs/screenshots/equipment-booking/catalog.png)

| 员工端 · 预约相机 | 管理端 · 现场交接 |
| --- | --- |
| [![查看当天已占用的两个时段，填写上午拍摄用途](docs/screenshots/equipment-booking/booking.png)](docs/screenshots/equipment-booking/booking.png) | [![今日工作台按预约时段列出五笔待领订单](docs/screenshots/equipment-booking/desk.png)](docs/screenshots/equipment-booking/desk.png) |
| **查看档期**　员工避开下午的两段预约，填写拍摄用途。 | **办理领用**　管理员能看到当天的五笔订单，已到领用时间的两笔可以办理交接。 |
| [![第二名员工提交重叠时段后收到冲突提示](docs/screenshots/equipment-booking/conflict.png)](docs/screenshots/equipment-booking/conflict.png) | [![订单预约 CAM-001，输入 CAM-002 后系统拒绝交接](docs/screenshots/equipment-booking/mismatch.png)](docs/screenshots/equipment-booking/mismatch.png) |
| **避免重复预约**　另一名员工提交重叠时段时，系统提示冲突，并保留已填的用途，方便改期。 | **防止拿错设备**　订单指定 `CAM-001`，输入同型号的 `CAM-002` 时，系统拒绝交接。 |

**归还后查看订单**　核对正确的机身编号后，管理员在 10:05 登记领用，11:48 登记归还。员工可以在同一条时间线上查看每次交接的时间和经办人。

![已归还的相机订单，交接时间线依次记录预约成功、登记领用和登记归还](docs/screenshots/equipment-booking/history.png)

## 本地启动

准备 Git、Go 1.23 或更高版本、Node.js 和 pnpm。以下步骤在 Windows 上使用 Go 1.23.8、Node.js 24 和 pnpm 10 验证。首次构建需要下载依赖或使用已有缓存。

```sh
git clone https://github.com/zhaokuankuan/ai-dev-platform.git
cd ai-dev-platform/web
pnpm install --frozen-lockfile
pnpm run build
cd ../server
go run ./cmd/server -addr 127.0.0.1:8080
```

1. 打开 [本地工作台](http://127.0.0.1:8080)。[健康检查](http://127.0.0.1:8080/api/ping) 应返回包含 `"pong": true` 的 JSON。
2. 新数据库会创建初始管理员。请在本地查看[账号初始化代码](server/internal/store/seed.go#L233-L254)中的 `Username` 和 `GenerateFromPassword`，使用其中的初始值登录。
3. 点击右上角头像，进入 **账号与系统设置 → 个人账号 → 修改登录密码**。

> [!WARNING]
> 默认安装使用固定的初始管理员密码，并允许注册。首次启动请保持仅本机可访问。向其他人开放前，请修改初始密码、检查注册策略和项目权限，并配置 HTTPS。关闭示例数据不会禁用初始管理员。

服务端以当前工作目录为基准读取 `../web/dist`，默认 SQLite 数据库位于 `server/data/platform.db`。如果健康检查正常而首页提示静态资源未构建，请检查 `web/dist/index.html` 是否存在，并确认从 `server/` 目录启动。

## 体验示例项目

新数据库默认提供「平台自举示例项目」。以下截图来自本地示例数据，使用 Playwright 无头浏览器采集。当前界面以中文为主。

1. **找出阻塞项。** 在「需求看板」勾选「隐藏空列」，找到开发待审的 #4。它依赖仍在开发中的 #2。切换到「开发甘特图」，对照两条需求的工期和进度。
2. **建立项目文档。** 进入「全景需求规划」，选中示例项目，点击「初始化 5 大标准 PRD 章节」。打开任一章节，查看修订历史和「自动注入 AI 上下文」开关。初始化会写入当前项目。
3. **查看交付记录。** 从「项目管理」进入工作台，切换到「质量与自测」。可以分别查看用例、夹具和执行报告。新项目在首次运行测试前没有执行记录。

<details>
<summary>查看开发甘特图和初始化后的 PRD</summary>

**开发甘特图** · 示例中的 #2 已完成 45%，#4 尚未开始。

![示例项目中五条需求的开发工期与完成进度](docs/screenshots/readme/timeline.png)

**全景需求规划** · 左侧选择章节，右侧编辑正文、查看历史或拆解需求。

![初始化后的五章 PRD，当前章节为产品愿景与用户角色](docs/screenshots/readme/prd.png)

</details>

## 从需求到交付

| 阶段 | 可以做什么 |
| --- | --- |
| 讨论与规划 | 用 SmartChat 整理需求草稿，导入 Word 或 Markdown 文档，维护 PRD 章节和史诗里程碑，拆解带前置依赖的子需求。 |
| 开发与审查 | 绑定本机代码目录，通过工作流调度 Agent，使用 Git worktree 隔离并行任务。在 WebTerm 查看终端，必要时人工接管，验收前检查 Git Diff。 |
| 测试与发布 | 管理 API、单元测试、Playwright E2E 和人工用例，查看报告和截图。按项目配置冒烟测试、质量门禁、多环境发布和回滚。 |
| 权限与集成 | 配置全局与项目角色、操作审计、模型渠道和用量统计。可选接入 MCP、飞书或钉钉。 |

## 接入执行节点

Agent 会在运行它的机器上操作文件和执行命令。建议用低权限账号和专用测试仓库试跑，先检查工作流模板、CLI 和目标目录。示例项目里的远程 Git 地址是占位地址。

1. 在「AI 执行与节点 → 节点与规则中心 → 对接码与安装指引」生成一次性对接码。
2. 在同一台机器上另开终端，从仓库根目录进入 `agent/`。将下方占位符替换为刚生成的对接码。

   ```sh
   cd agent
   go run ./cmd/agent -server http://127.0.0.1:8080 -enroll "<ENROLL_CODE>"
   ```

3. 确认「执行节点」显示在线，再进入项目工作台的「工作区与仓库」绑定本机目录。设备状态默认保存在用户主目录下的 `.aidev-agent/`，同一配置再次启动可省略 `-enroll`。
4. 使用 AI 功能前，在「模型接入」配置服务，或在执行节点安装并配置工作流所选的 CLI。跨机器部署时，使用节点可访问的 HTTPS 服务地址。

## 配置

本地体验可以直接使用默认值。自定义时，参考 [配置示例](server/config.example.yaml) 创建 `server/config.yaml`，也可通过 `-config` 指定路径。环境变量的处理见 [config.go](server/internal/config/config.go)。

| 配置项 | 环境变量 | 用途 |
| --- | --- | --- |
| `server.addr` | `AIDEV_ADDR` | 监听地址。命令行 `-addr` 优先，程序默认监听 `:8080`。 |
| `server.web_dist_dir` | `AIDEV_WEB_DIST` | 前端构建目录，默认 `../web/dist`。 |
| `server.seed_demo` | `AIDEV_SEED_DEMO` | 首次启动前设为 `false` 可跳过示例项目，已有数据会保留。 |
| `database.driver` / `database.dsn` | `AIDEV_DB_DRIVER` / `AIDEV_DB_DSN` | 默认使用 SQLite WAL，也可配置 PostgreSQL 或 MySQL。 |
| `upload.dir` | `AIDEV_UPLOAD_DIR` | 附件目录，默认 `./data/uploads`。 |

请将本地配置、数据库、上传文件和 Agent 状态目录排除在版本控制之外。使用外部数据库时，注意服务端会把连接串打印到启动输出中，分享日志前请脱敏。

## 开发与测试

- [web/](web/) 使用 React 18、TypeScript、Vite 和 Semi Design。保持后端运行，在 `web/` 执行 `pnpm run dev`，访问 [Vite 开发服务器](http://localhost:5173)。`/api` 和 `/mcp` 代理到 `127.0.0.1:8080`。
- [server/](server/) 是 Go API、工作流调度和静态文件服务。[agent/](agent/) 是独立的 Go 模块，负责终端、Git 和测试执行。
- Windows 下若 PowerShell 模板语法测试报告引号未闭合，先将当前终端的输入和输出编码切换为 UTF-8，再运行测试。

```powershell
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
```

从仓库根目录运行以下命令。

```sh
cd server
go test ./...
cd ../agent
go test ./...
cd ../web
pnpm run build
```

## 更多文档

[快速使用手册](docs/quick_start_manual.md) · [PRD 与史诗规划](docs/planning_prd_epic_guide.md) · [质量与测试中心](docs/qa_center_guide.md) · [早期架构与路线图](docs/architecture_and_roadmap.md)
