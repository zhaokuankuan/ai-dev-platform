# AI自动化开发平台 (`1.0.0-v1`)

智能项目研发与自动化交付平台（Monorepo：`server/` Go 服务端 + `agent/` 跨平台执行节点 + `web/` React & Semi Design 工作台）。

## 核心能力（V1 全量已实现）

- **项目交付底座（M1）**：双层 RBAC（全局角色 + 项目级覆盖/权限叠加）、需求 9 状态全生命周期、子模块加权进度、前置需求 DFS 循环依赖检测、五阶段流转板、开发甘特图（返工高亮）、功能区/成员分析、UTF-8 BOM CSV 导出、附件上传与在线预览、审计操作日志、多风格/深浅色主题。
- **模型接入与 SmartChat 智能会话（M2）**：OpenAI / Anthropic / 本地演示多渠道管理与连通实测、四类 Token 单价（含 5m/1h 缓存写）、可选内置 LLM 反向代理网关（`/proxy/v1/*`）；三栏 SmartChat 工作台支持内置 API / 节点 CLI 双模、双 SSE 流式推送、7 种工具模式、结构化需求草稿（编辑/查重/一键正式入库）、需求修改建议卡、多人共聊邀请与副本分享。
- **跨平台 Agent、WebTerm、自动化工作流与 MCP 网关（M3）**：
  - 跨平台执行节点 `aidev-agent`：一次性对接码换长期设备凭据、WSS 单隧道多路复用与断线指数退避重连、交互式终端、远端文件浏览/读写、`git worktree`、规则/Skill/环境变量同步与 Claude JSONL 用量采集。
  - 前端 `xterm.js` WebTerm 终端、AI CLI 状态流水线、预设脚本/安全片段、定时输入调度、远端文件浏览抽屉。
  - 自动化工作流引擎（`{{变量}}` 模板校验 + 修订历史回滚）、全局 AI 开发停止总闸（Kill-Switch）、人工接管 / 旁路会话与按项扩权审批队列。
  - **MCP Spec `2025-06-18` 网关**：`/mcp/v1`（Streamable HTTP）与 `/mcp/v1/sse`（HTTP+SSE）双传输、52 个实时工具、RPM 限流、读写权限隔离、审计明文查看与自动生成实时手册（`/api/v1/mcp/manual/view` & `/api/v1/mcp/manual.json`）。
- **复杂功能并行、节点治理、IM 双向协同与三源计量（M4）**：
  - 复杂功能 DAG 并行泳道规划、`可供下游使用` 解锁、分段接力交接记录与合入收尾阶段。
  - 节点管理、全局规则 `CLAUDE.md` 中心/版本回滚/跨节点差异矩阵与一键提升通用、Skill 中心多端下发、托管环境变量（`global.env` / `p<id>.env` + 审计明文查看）。
  - 飞书 / 钉钉 HMAC-SHA256 加签 Webhook 推送与群内 `@Bot` 双向入站路由至 SmartChat。
  - 三源 Token 计量（内置 API 引擎 / LLM 反代 / 节点 CLI JSONL）、趋势图与多维下钻、5h/7d 订阅套餐水位监控、优先 API 滞回调度策略。
- **全自动交付闭环与多环境发布流水线（M5）**：
  - 需求详情内置 **代码变更（Git Diff）** 实时预览、需求分支隔离（`feat/req-ID`）与验收通过一键 Commit / Merge / Push。
  - **测试环境自动启动与健康探针**：开发完成进入「待测试」自动下发后台重启命令、自动探测 HTTP 状态灯，启动异常时支持一键将错误日志回传 AI 自动修复。
  - **返工上下文自动注入**：打回返工时自动把历次返工原因、报错日志与仓库最近 Diff 摘要注入 AI Prompt。
  - **项目级串行排队 / Git Worktree 并行防冲突**：同项目多需求自动排队调度，前序完结自动出队启动下一个。
  - **多环境发布流水线**：支持测试 / 预发 / 生产多环境（本地 Agent 命令 / 远端 SSH / Webhook）、一键发布、回滚与发布历史审计，并提供 Python / Node+React / Go / Java 技术栈一键初始化模板与项目级开发规范注入。
- **质量与测试中心（QA Center，M6）**：
  - 结构化 **测试资料库**（测试套件、API / 单元测试 / Playwright E2E / 人工清单 4 类用例、测试账号/环境变量/数据集/接口契约夹具库）。
  - **原生自动化测试执行引擎**：Agent 内置无代理 Go HTTP 接口断言链（支持变量提取与 Cookie 传递）、CLI 单元测试自动解析、Playwright 无头浏览器 E2E 步骤执行与高清真机截图自动上传。
  - **AI 一键生成测试用例 & 冒烟质量门禁**：大模型读取项目规范、夹具与需求一键生成用例入库；测试环境健康探测通过后自动执行 P0 冒烟回归并将结果与截图回写需求「验收报告」，失败用例支持一键回传 AI 自动修复。
- **项目全景需求文档（PRD）与史诗里程碑规划（M7）**：
  - **全景需求文档中心（SSOT）**：多章节 Markdown PRD 编辑/预览、修订快照与一键回滚、`Pinned to AI` 上下文注入开关、标准 5 章节模板与 **AI 逆向初始化 PRD**。
  - **史诗 / 里程碑路线图（Epic）**：按版本标签（`V1.0` / `V1.1`）聚合子需求、加权进度条、计费点数与 AI 费用统计，支持存量需求一键归属、按史诗筛选看板/需求列表与一键触发里程碑全量回归测试。
  - **AI 一键拆解带依赖链子需求 & 活文档闭环**：AI 读取全景 PRD 或业务目标一键拆解为带 `depends_on_indices` 前置依赖链的原子需求并批量入库；SmartChat 对话支持一键沉淀至 PRD 或转为 Epic；需求验收通过时可选一键 AI 反哺全景 PRD；自动化工作流自动注入 `{{project_prd}}` / `{{epic_context}}` 且 MCP 新增 `get_project_prd`、`list_project_epics`、`update_project_doc` 3 个工具。

## 目录结构

- `docs/quick_start_manual.md`：快速使用手册（含实景截图、自动化闭环与运维 FAQ）
- `docs/planning_prd_epic_guide.md`：全景需求文档（PRD）、史诗规划（Epic）与 AI 一键拆解使用指南
- `docs/qa_center_guide.md`：质量与测试中心（测试资料库、API/单测/E2E 自动化与冒烟门禁指南）
- `docs/architecture_and_roadmap.md`：架构设计与 M1–M4 实施蓝图
- `devpact_platform_analysis.md`：平台功能与架构调研分析报告
- `server/`：Go 1.23 服务端（纯 Go SQLite WAL 零依赖默认起步，支持 PostgreSQL / MySQL 与 ClickHouse 接口抽象）
- `agent/`：Go 1.23 跨平台执行节点（Windows / Linux / macOS）
- `web/`：React 18 + Vite + TypeScript + Semi Design + xterm.js 工作台
- `scripts/`：一键构建与启动脚本

## 快速启动

### 1. 一体化构建并运行（Windows）
```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1
cd server
.\aidev-server.exe -addr :8080
```
访问 `http://localhost:8080`，默认管理员账号：`admin` / `admin123`。

### 2. 接入执行节点 Agent
在页面 **「节点与规则中心 -> 对接码」** 生成对接码（如 `EC-XXXX`），然后在目标机器执行：
```powershell
.\agent\aidev-agent.exe -server http://localhost:8080 -enroll EC-XXXX
```

### 3. 前后端开发模式
- 后端：`cd server; go run ./cmd/server`
- 前端：`cd web; pnpm.cmd run dev`（访问 `http://localhost:5173`，自动代理 `/api` 至 `:8080`）

### 4. 运行自动化集成测试
```powershell
cd server
go test -v ./...
```
