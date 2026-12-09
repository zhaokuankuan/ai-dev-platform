# AI自动化开发平台 — 架构设计与分阶段实施蓝图（V1 定稿）

> 本文档基于全链路设计访谈（`/grill-me`）达成的 11 项共识编制，作为 `D:\dp` Monorepo 从 **M1 → M4** 渐进式研发与验收的唯一基线规范。  
> 平台正式名称：**AI自动化开发平台**（支持在系统设置中按需调整品牌展示名与显示名映射）。

---

## 一、已敲定的 11 项核心设计决策

| # | 决策分支 | 最终定稿方案 | 关键约束与扩展预留 |
| :-: | --- | --- | --- |
| 1 | **产品定位与组织形态** | 团队/企业内部研发交付（单组织多项目） | 所有业务主表强制预留 `tenant_id` 字段，未来可平滑升级多租户 |
| 2 | **AI 执行引擎** | **双模混合架构**（Agent 调度真实 AI 编码 CLI + 平台内置 OpenAI/Anthropic 兼容 API 引擎） | 无节点时可用内置 API 跑 SmartChat/需求整理；绑定节点后由 CLI 直接读写真实代码库 |
| 3 | **V1 功能范围** | **5 大核心底座 + 4 大高级模块**：① 认证/双层 RBAC/项目管理 ② SmartChat 智能会话 ③ 需求全生命周期与流转看板 ④ 工作流/Agent/WebTerm/人工接管 ⑤ MCP 网关与模型接入 + ⑥ **复杂功能分模块并行** ⑦ **全局规则/Skill/托管环境变量** ⑧ **飞书/钉钉群机器人协同** ⑨ **完整 Token 与额度统计** | GitLab CI 多线发布、KVM 虚拟机池、Passkey/CTID/水印/行为审计、浏览器直连 AEAD/WebTransport 规划在 V2/V3 |
| 4 | **技术栈与 UI** | **Go 1.23**（服务端 + Agent）+ **React / Vite / TypeScript** + **Semi Design** | 前端配套 Zustand、xterm.js、CodeMirror、VChart/ECharts |
| 5 | **存储与时序分析** | **零依赖双驱抽象**：本地默认纯 Go SQLite（WAL 模式）一键启动；生产支持切换 PostgreSQL / MySQL | 时序存储抽象 `TelemetryStore` 接口，预留 ClickHouse 实现，未配置时自动降级走主库 |
| 6 | **认证与安全基线** | 账号密码（JWT + HttpOnly Cookie）+ 可选飞书/钉钉 OAuth + **双层 RBAC（全局角色 + 项目角色 + 项目补充权限）** + 敏感操作日志 | 预留 `AuthProvider`、Passkey、Reauth 二次验证钩子 |
| 7 | **Agent 与终端传输** | 跨平台 Go Agent（Linux/macOS 走 `PTY + tmux`，Windows 原生 `ConPTY` 支持本机直跑）+ 一次性对接码换长期设备凭证 + 服务端 WSS 单连接多路复用 | 预留内置 CA mTLS 1.3 与客户端直连（Direct Ticket / WebTransport）接口 |
| 8 | **代码仓与并行隔离** | **平台无关通用 Git 模式**（本地目录或任意 GitLab/GitHub/Gitee URL）；单会话走需求分支，复杂功能并行自动用 `git worktree` 按模块物理隔离工作目录 | 收口线统一集成测试、合并回目标分支并清理 worktree |
| 9 | **IM 机器人集成** | **单向 Webhook 加签推送 + 飞书 WebSocket / 钉钉 Stream 免公网双向长连接** | 无需公网回调域名即可在群内 `@机器人` 双向同步 SmartChat 并推送交互卡片 |
| 10 | **Token 与额度计量** | **三源统一计量**：内置 API 引擎直记 + 可选平台 LLM 反向代理网关精确计量 API 节点 + Agent 每 10 秒解析本地 CLI 会话 JSONL 上报四类 Token 与估算 5h/7d 水位 | 区分 `input` / `output` / `cache_read` / `cache_write(5m/1h)`，支持模型价目表与汇率换算 |
| 11 | **工程结构与交付节奏** | `D:\dp` 单仓 Monorepo（`server/` + `agent/` + `web/` + `docs/`），中文优先并预置 i18n 钩子，分 **M1 → M4** 四个可运行里程碑逐个编译验证交付 | 每个里程碑提供一键启动脚本与端到端冒烟验证 |

---

## 二、Monorepo 目录规划

```text
D:\dp\
├── docs\
│   ├── devpact_platform_analysis.md      # 对标平台全量分析报告（可保留作参考）
│   └── architecture_and_roadmap.md       # 本文档：架构设计与 M1-M4 实施蓝图
├── server\                               # Go 1.23 服务端（单体模块化）
│   ├── cmd\server\main.go                # 入口（支持内嵌 web/dist 单二进制部署）
│   ├── internal\
│   │   ├── config\                       # YAML/Env 配置加载（DB/ClickHouse/OAuth/IM/Proxy）
│   │   ├── store\                        # 存储层（GORM + 纯 Go SQLite/PG/MySQL + TelemetryStore）
│   │   ├── model\                        # 全量领域实体（统一含 TenantID）
│   │   ├── auth\                         # JWT/Cookie、双层 RBAC、飞书/钉钉 OAuth、审计中间件
│   │   ├── project\                      # 项目空间、成员、角色覆盖、节点绑定、功能分类/功能区
│   │   ├── requirement\                  # 需求状态机、补充信息、前置依赖(环检测)、附件、看板聚合
│   │   ├── smartchat\                    # SmartChat 会话引擎、SSE Hub、7种工具模式、草稿/修改建议/分享
│   │   ├── llm\                          # 内置 OpenAI/Anthropic 兼容客户端 + 可选 LLM 反向代理网关
│   │   ├── workflow\                     # 工作流模板引擎、调度器、凑批、人工接管/旁路扩权、熔断总闸
│   │   ├── complex\                      # 复杂功能分模块并行调度、DAG、交接报告、补充路由、收口编排
│   │   ├── term\                         # Agent 对接码注册、WSS 隧道网关、PTY 转发、CLI 状态机解析
│   │   ├── governance\                   # 全局规则(CLAUDE.md)、Skill 中心、托管环境变量与漂移矩阵
│   │   ├── mcp\                          # MCP Spec 2025-06-18 (/mcp/v1 & /mcp/v1/sse)、工具注册与动态手册
│   │   ├── im\                           # 飞书/钉钉加签 Webhook + 飞书 WS / 钉钉 Stream 双向适配器
│   │   └── metering\                     # 三源 Token 汇总、模型价目表、汇率、节点 5h/7d 额度与 API 优先调度
│   └── go.mod
├── agent\                                # Go 1.23 跨平台执行端（aidev-agent）
│   ├── cmd\agent\main.go                 # 启动、对接码注册、后台服务运行
│   ├── internal\
│   │   ├── tunnel\                       # 出向 WSS 长连接 + 指数退避重连 + 帧多路复用
│   │   ├── pty\                          # 跨平台 PTY 抽象（pty_unix.go: PTY+tmux / pty_windows.go: ConPTY）
│   │   ├── gitops\                       # 通用 Git 检出、需求分支、git worktree 并行隔离与清理
│   │   ├── syncer\                       # 托管 Env / Skills / CLAUDE.md 本地同步与漂移扫描
│   │   ├── collector\                    # 每 10s 解析 ~/.claude 等 JSONL 上报 Token + 主机资源 + CLI 状态检测
│   │   └── fs\                           # 节点受控文件浏览与安全产出目录取件（防符号链接逃逸）
│   └── go.mod
├── web\                                  # React + Vite + TypeScript + Semi Design 前端
│   ├── src\
│   │   ├── api\                          # Axios 统一客户端 + SSE 封装 + WebSocket 终端客户端
│   │   ├── stores\                       # Zustand 状态管理（auth/theme/sider/term/smartchat）
│   │   ├── i18n\                         # 轻量 t() 钩子（默认 zh-CN，预置多语言扩展）
│   │   ├── layouts\                      # 双壳保活布局（AdminShell + TermRuntimeHost/TermLiveLayer）
│   │   ├── pages\                        # 按业务域拆分的懒加载路由页
│   │   └── components\                   # 通用业务组件（FlowBoard/RequirementDetail/ComplexPane/XTermPane 等）
│   └── package.json
└── scripts\                              # Windows/Linux 一键开发启动与构建脚本
```

---

## 三、核心领域模型与存储设计（全表预留 `tenant_id`）

### 1. 关系型主库核心表群（SQLite WAL / PostgreSQL / MySQL 通用）
* **账号与权限**：`users`、`roles`（`scope`: 1 全局 / 2 项目）、`role_permissions`、`operation_logs`
* **项目与协作**：`projects`（含 `git_url`、`default_branch`、`enable_release_stage`、`auto_workflow`）、`project_members`（`project_role_id` + `extra_perms_json`）、`project_nodes`、`project_func_areas`、`project_feature_categories`
* **需求生命周期**：`requirements`（状态 `0..8`、分类 `0..12`、`exec_mode`: 自动/单会话/分模块并行、`ai_locked`、`back_count`、`billing_points`）、`requirement_modules`（含 `depends_on_json`、`downstream_ready`、`worktree_path`、`lane_no`）、`requirement_prereqs`、`requirement_supplements`、`requirement_logs`、`requirement_attachments`、`requirement_tags`
* **SmartChat**：`smart_chats`（`mode`: api/cli、`tool_mode`、`context_percent`、`archived`）、`smart_chat_projects`、`smart_chat_messages`（`role`: user/ai/system/query_result、`via`: web/feishu/dingtalk、`steps_json`）、`smart_chat_drafts`（18 标准字段 + 字段锁 + 状态）、`smart_chat_req_edits`、`smart_chat_shares`、`smart_chat_members`（7 项共聊权限）
* **工作流与复杂并行**：`workflows`、`workflow_revisions`、`workflow_runs`、`requirement_takeovers`（人工/旁路）、`bypass_auth_requests`、`complex_handoffs`
* **节点与治理**：`enrollment_codes`、`agents`（含设备凭据哈希、OS、能力集、并发与内存阈值、最后心跳）、`term_sessions`、`session_groups`、`global_rule_versions`、`agent_rule_states`、`skills`、`skill_versions`、`node_env_vars`、`node_env_overrides`
* **MCP / 模型 / IM / 计量**：`mcp_keys`（普通/管理/节点/临时密钥、读写档位、作用域、限流）、`model_channels`、`model_prices`、`im_channels`（Webhook/飞书 WS/钉钉 Stream 绑定）、`token_usage_records`、`agent_plan_quotas`

### 2. 时序存储抽象接口（`TelemetryStore`）
* 统一封装 `RecordTokenUsage`、`QueryTokenSeries`、`RecordTermLog`、`SearchTermLogs`、`RecordAgentMetrics`、`QueryAgentMetrics`。
* **本地/轻量模式**：直接写入主库（SQLite/PG）分表并按 TTL 定时清理。
* **大规模模式**：配置 `clickhouse.dsn` 后自动切换为 ClickHouse 批量异步写入与秒级聚合查询。

---

## 四、核心协议与接口契约规范

1. **REST API（`/api/v1/*`）**：统一返回 `{"code": 0, "data": ..., "msg": ""}`；双层 RBAC 鉴权中间件自动解析用户全局角色 + 目标项目角色 + 项目补充权限。
2. **SSE 事件流**：
   * `/api/v1/smart-chats/list-events`：会话列表状态实时变动（回答中/查询中/待回复/已结束）。
   * `/api/v1/smart-chats/:id/events`：AI 思考/工具步骤/增量文本/草稿更新/派生查询进展实时推送。
3. **Agent ↔ Server 单隧道多路复用协议（`/api/v1/agent/ws`）**：
   * 二进制/JSON 混合帧：`{type, stream_id, payload}`。
   * 控制面消息：`heartbeat`、`metrics`、`token_batch`、`cli_state`、`session_create/resize/close/input`、`git_worktree_create/merge/cleanup`、`sync_env/skills/rules`、`fs_op`。
   * 数据面消息：`pty_stdout`、`pty_stdin`（按 `stream_id` 零拷贝路由至浏览器订阅者及审计落库）。
4. **MCP 协议网关（Spec 2025-06-18）**：
   * Streamable HTTP：`POST /mcp/v1`；兼容 SSE：`GET /mcp/v1/sse` + `POST /mcp/v1/messages`。
   * 鉴权：`Authorization: Bearer dp-mcp-...`，与 Web 端共享同一套 Service 层和 RBAC 校验，额外叠加密钥只读/读写档位、限流器、项目/节点作用域与临时密钥需求绑定。
   * 公开自生成手册：`GET /api/v1/mcp/manual/view`（Markdown）与 `GET /api/v1/mcp/manual.json`（JSON Schema）。
5. **可选 LLM 反向代理网关（`/proxy/v1/*`）**：
   * 兼容 OpenAI `/v1/chat/completions` 与 Anthropic `/v1/messages`（含流式 SSE），透传上游并在响应末尾提取精确 Token 落入计量中心。

---

## 五、四阶段可运行里程碑（M1 → M4）

### Milestone 1：工程底座、认证权限、项目管理与需求看板
* **交付物**：
  * 初始化 `D:\dp` Monorepo（`server/` + `agent/` + `web/` + `scripts/`），建立纯 Go SQLite WAL 自动建表与种子管理员初始化。
  * 实现登录认证（账号密码 JWT + 预留飞书/钉钉 OAuth 接口）、双层 RBAC 权限树与角色管理、操作审计日志。
  * 实现项目管理（通用 Git 仓地址/分支配置、成员与项目角色/补充权限、功能分类与功能区）。
  * 实现需求全生命周期（8 状态流转、12 分类、需求详情与时间线、补充信息、前置依赖防环校验、附件上传预览）与 Semi Design **流转看板（FlowBoard）** + 基础统计看板。
* **验收标准**：本地一键启动后端+前端，浏览器可完成登录 → 建项目/角色 → 录需求 → 审核/流转/退回返工/看板拖拽与筛选全流程，Go 单元测试与前端 `tsc/build` 全绿。

### Milestone 2：SmartChat 智能会话与双模 LLM 引擎
* **交付物**：
  * 实现模型接入配置（OpenAI / Anthropic 兼容渠道、模型测试、价目表）与内置 LLM Tool-Calling 引擎。
  * 实现完整 **SmartChat 工作台**（多项目/自由会话、侧栏分组搜索归档、SSE 实时流与执行步骤折叠、停止与重试、上下文占比提示）。
  * 实现核心工具模式（需求访谈、会议纪要转需求、项目现状速览、进展报告、立项分析）+ **结构化需求草稿**（字段锁、查重、一键正式录入）+ **已有需求修改建议卡片** + 多人同聊/复制续聊分享链接。
* **验收标准**：配置任意 OpenAI/Anthropic 兼容 Key 后，可在 `/smart-chat` 实时流式对话、产出结构化需求草稿并一键入库到看板，且自动记录该次对话的精确 Token 与费用。

### Milestone 3：跨平台 Agent、WebTerm 保活终端、工作流调度与 MCP 网关
* **交付物**：
  * 实现 `agent/` 跨平台执行端（对接码换长期凭证、WSS 多路复用隧道、Windows ConPTY + Linux/macOS PTY/tmux、CLI 状态检测、安全文件浏览）。
  * 实现前端 **双壳保活 WebTerm**（`xterm.js` 实时终端、多会话分屏/切换不断连、流水线状态监视面板、输入历史与预设片段）。
  * 实现 **工作流引擎与人工接管**：提示词模板（`{{变量}}` 校验与版本还原）、自动/手动派发 AI CLI 任务、AI 开发锁、阻塞上报、人工接管与旁路会话扩权审批、全站需求开发熔断开关。
  * 实现 **MCP Spec 2025-06-18 服务网关**（`/mcp/v1` + `/mcp/v1/sse` + 动态手册 + 临时密钥隔离），并将 SmartChat 打通至 CLI 节点模式（支持直接读代码与自动派生「问题查询」）。
* **验收标准**：本机 Windows 直接运行 `aidev-agent` 接入平台，在浏览器打开 WebTerm 操控终端；新建需求触发工作流拉起本机 CLI/脚本通过临时 MCP 密钥回写进度至 100%；Cursor/Claude Desktop 可直连 `/mcp/v1` 操作需求与终端。

### Milestone 4：复杂功能分模块并行、节点治理、IM 双向协同与三源 Token 计量
* **交付物**：
  * **复杂功能分模块并行**：主控拆模块 → `complex_plan_submit` DAG → Agent `git worktree` 按模块物理隔离并行线 → `complex_module_available` 提前解锁下游 → 上下文阈值收尾交接（`complex_handoff_submit`）→ 补充路由 → 收口线合并与清理。
  * **节点治理中心**：全局规则 `CLAUDE.md` 中心/本地拆分与跨节点差异矩阵、Skill 中心化多版本下发、托管环境变量（`global.env` / `p<id>.env`）与漂移检测。
  * **飞书/钉钉双向协同**：加签 Webhook 通知卡片（流转/待介入/24h 战报）+ 飞书 WS / 钉钉 Stream 免公网长连接接收群内 `@机器人` 消息双向同步 SmartChat。
  * **三源 Token 计量与额度调度**：内置 API 记账 + 可选 LLM 反向代理网关（`/proxy/v1/*`）+ Agent 每 10 秒解析 CLI JSONL 上报四类 Token 与 5h/7d 额度水位 + 多维图表看板与 API 优先滞回调度。
* **验收标准**：复杂需求可在本地模拟多模块 `git worktree` 并行推进与交接；节点规则/Skill/环境变量同步与漂移告警可验证；飞书/钉钉 Webhook 与长连接适配器通过集成测试；Token 统计面板准确汇聚三源用量与费用。
