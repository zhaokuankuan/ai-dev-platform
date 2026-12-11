# AI自动化开发平台 · 快速使用手册

> 本手册基于你当前已完成部署并跑通闭环的真实环境编写（控制面：`http://<YOUR_SERVER_IP>:8080`，本地私有代码执行节点：`ag-0fd532ad03cd`），汇总了从登录初始化、模型接入、本地节点挂接到自动化编码、测试环境启停与日常运维的全部核心操作。

---

## 一、整体架构与自动化闭环

平台采用 **「云端控制面 + 本地私有执行端」分离架构**：代码与 Git 凭证完全留在本地，由本地 `aidev-agent.exe` 主动向云端建立单向 WebSocket 隧道，无需公网 IP 或内网穿透。

`mermaid
flowchart LR
    U["用户浏览器 (Web 控制台)"] --> S["云端控制面 aidev-server (:8080)"]
    S <-->|"内网直连 /v1"| M["同机 Sub2API (:18080)"]
    S <-->|"单向出网 WebSocket 隧道"| A["本地 Windows aidev-agent.exe"]
    A --> C["本地 Codex CLI (codex.cmd exec)"]
    C --> R["本地私有 Git 仓库 (E:/git/AI-IM)"]
    C -->|"临时 MCP Key 回写进度 100%"| S
    A --> T["本地测试环境 (:9000)"]
`

### 当前环境核心信息速查

| 组件 | 地址 / 路径 | 说明 |
| :--- | :--- | :--- |
| **Web 控制台** | `http://<YOUR_SERVER_IP>:8080` | 公网访问，已关闭自助注册 |
| **云端部署目录** | `/opt/ai-dev-platform/` | `aidev-server`、`config.yaml`、`web/dist`、`data/platform.db` |
| **云端守护服务** | `aidev-server.service` | `systemd` 开机自启，常驻内存约 23 MB，已配 2 GB Swap |
| **默认模型网关** | `http://127.0.0.1:18080/v1` | 同机 `Sub2API (CPA-Codex)` 内网直连，已载入 14 个模型 |
| **本地执行节点** | `E:\git\dp\ai-dev-platform\agent\aidev-agent.exe` | 已绑定节点 `ag-0fd532ad03cd`（`DESKTOP-E8QN5NF`） |
| **一键启动脚本** | `E:\git\dp\ai-dev-platform\agent\start-agent.ps1` | 重启电脑后双击或命令行执行即可自动重连 |
| **示例项目目录** | `E:\git\AI-IM` | 项目 `#1`「智能客服平台」，测试环境运行于 `http://127.0.0.1:9000` |

---

## 二、登录、安全与账号权限

### 1. 登录平台
打开 `http://<YOUR_SERVER_IP>:8080` 进入登录页：
- **安全加固已完成**：`/opt/ai-dev-platform/config.yaml` 中已设置 `register_enabled: false`（关闭公网自助注册）与 `seed_demo: false`（清理模拟演示数据且重启不复原）。
- **已有账号**：
  - `admin`：系统管理员（负责用户管理、节点对接码、全局配置）
  - `zhaokk`：研发成员（`rd_member`，负责日常需求开发、SmartChat、工作流、WebTerm 与 MCP）

![登录界面（已关闭公网自助注册）](screenshots/01_login.png)

### 2. 给其他同事开号（双层 RBAC）
1. 用 `admin` 登录 → 左侧 **「账号与系统 → 用户管理」** → 新建账号并选择全局角色（`系统管理员` / `研发成员` / `只读成员`）；
2. 去 **「项目交付 → 项目管理」** 点开具体项目的 **「成员管理」**，把新成员拉入项目并分配项目角色（`项目负责人` / `项目研发` / `项目测试` / `产品/需求方`）。

> [!TIP]
> 成员只有被加入某个项目后，才能在「项目看板」和「需求开发」中看到该项目的需求卡片与详情。

---

## 三、大模型渠道配置（已接入本机 Sub2API）

进入左侧 **「接入与观测 → 模型接入」**，当前已配置好默认渠道 **`Sub2API (CPA-Codex)`**：
- **协议**：`openai`
- **Base URL**：`http://127.0.0.1:18080/v1`（云端本机内网直连，零跨网延迟）
- **支持模型**：`gpt-6.2-sol`（默认首选）、`gpt-6.2-astra`、`gpt-6.1-sol` 等共 14 个模型
- 点击操作栏 **「实测」** 可随时检验渠道连通性。

![模型接入与价目管理界面](screenshots/09_model_access.png)

> [!NOTE]
> 如需后续再接入 Gemini 账号：可在服务器 Sub2API 后台（`https://<YOUR_SERVER_IP>`）新增 Gemini/Antigravity 账号与分组并生成 Key，再回到本页「新增模型渠道」填写 `http://127.0.0.1:18080/v1` 与新 Key 即可作为第二可选渠道。

---

## 四、本地代码执行节点（`aidev-agent.exe`）接入

### 1. 日常启动（已绑定过的电脑）
本机首次绑定后的设备凭据已持久化在 `C:\Users\admin\.aidev-agent\credentials.json`。以后电脑重启后，只需在 PowerShell 运行：
`powershell
E:\git\dp\ai-dev-platform\agent\start-agent.ps1
`
启动后进入平台 **「AI 执行与节点 → 节点与规则中心」**，确认节点显示绿色 **「在线」** 及实时 CPU / 内存 / PTY 占用：

![节点与规则中心（本机 Windows 节点在线）](screenshots/06_nodes.png)

### 2. 接入新开发机 / 测试服务器
1. 在 **「节点与规则中心 → 对接码与安装指引」** 标签页点击 **「生成对接码」**，获得 **`EC-XXXXXXXX`** 开头的对接码；
2. 在目标机器执行：
   `powershell
   .\aidev-agent.exe -server http://<YOUR_SERVER_IP>:8080 -enroll EC-XXXXXXXX -name "节点名称"
   `

> [!WARNING]
> **注意区分两种密钥**：`EC-...` 是「节点与规则中心」生成的**节点对接码**；`mcp_...` 是「MCP 接入」生成的 **MCP 密钥**，二者不可混用。

---

## 五、全自动研发闭环：从聊需求到 AI 写代码

### 第 1 步：配置项目的自动化开关（项目管理）
进入 **「项目交付 → 项目管理」** 新建或编辑项目：
- **本地工作目录（`local_workdir`）**：填写本地私有 Git 仓库绝对路径（如 `E:\git\AI-IM`）；
- **Git 仓库地址 / 默认分支**：如实记录即可（云端不会主动 clone 私有仓，无需上传 Git 密钥）；
- **4 个流程开关按需开启**：
  - **启用「待上线」流程环节**：开发完成后先进「待上线」，发版后再转「待测试」；
  - **需求免审直通开发待审**：跳过人工审核，入库直接进入「开发待审」；
  - **进入开发自动触发工作流**（`智能客服平台` 已开启）：点击「进入开发 / 批量进入开发」后自动派发给在线本地节点写代码；
  - **开发待审自动进入开发**：与上一项同时开启时，实现「需求入库 → 自动进开发 → 自动拉起 AI 写代码」全无人值守闭环。

### 第 2 步：在「智能会话（SmartChat）」梳理需求并一键入库
进入 **「项目交付 → 智能会话」**：
1. 点击 **「新建智能会话」**（可选「内置 API」走 Sub2API，或选「节点 CLI」直接读本地私有代码）；
2. 选择工具模式（如「业务需求访谈」「立项分析」「会议纪要转需求」），与 AI 多轮流式对话梳理需求；
3. 右侧栏会自动沉淀 **结构化需求草稿**，支持在线编辑、重复检测和 **「一键正式入库」**；
4. 不再需要的会话可直接在左侧列表或顶部工具栏点击 **「删除」** 永久清理。

![SmartChat 智能会话三栏工作台](screenshots/04_smartchat.png)

### 第 3 步：自动触发 AI 工作流编码与完结收敛
当需求进入「开发中」时，平台会自动匹配 **「AI 执行与节点 → 工作流引擎」** 中的模板并派发给本机 `aidev-agent.exe`：
- 3 套默认工作流均已适配 Windows 环境：服务端通过 `AIDEV_PROMPT_B64` 环境变量无损传递 UTF-8 中文需求全文，由本机解码并调用 `codex.cmd exec -s workspace-write -c approval_policy=never --skip-git-repo-check -` 在 `local_workdir` 下直接编码与自测；
- 开发与自测完成后，AI 会自动使用平台注入的临时 MCP 密钥调用 `requirements_update_progress(progress=100)` 回写进度、自动将对应的工作流 Run 标记为 **「已完成」** 并释放 `ai_locked` 锁定。

![工作流模板（已适配 Windows Codex CLI）](screenshots/07_workflows.png)

![工作流运行监控（Run #3 / #4 已自动完结）](screenshots/07b_workflow_runs.png)


> [!TIP]
> 在 **「项目看板」** 或 **「需求开发」** 中点击任意需求卡片/表格行，右侧会弹出 **需求详情抽屉**，可查看需求全文、进度流转、手动触发/重置工作流、发起人工接管以及推进「发布上线 / 测试确认通过」。

---

## 六、WebTerm 终端与一键启停测试环境

进入 **「AI 执行与节点 → WebTerm 终端」**：
- **历史输出自动回放**：点选左侧任意会话（包括已完成的工作流会话 `wf-r1-l1`、`wf-r3-l1` 或测试会话 `ai-im-test`），即使服务端重启过也会从数据库自动回放最近输出，不会黑屏；
- **状态标签准确自恢复**：`working`（运行中）、`idle`（空闲）、`done`（已退出）、`asking`（等待确认）、`error`（仅真实行首异常）；发送新命令或回到提示符会自动清掉旧状态；
- **顶部预设脚本（带运行中转圈高亮）**：点击某个预设脚本后，按钮自动切换为蓝色高亮并带 **转圈加载动画（运行中）**，命令结束后自动停止转圈。

![WebTerm 终端：历史回放、干净状态标签与 4 个预设脚本](screenshots/08_webterm.png)

### 已为「智能客服平台」配好的 4 个一键预设脚本

| 预设名称 | 用途 | 使用建议 |
| :--- | :--- | :--- |
| **`启动测试环境 (9000)`** | 以 `python -u server.py --host 0.0.0.0 --port 9000` 启动实时无缓冲测试服务 | 在 **`ai-im-test`** 会话点击 |
| **`停止测试环境 (9000)`** | 自动查杀监听 9000 端口的测试服务进程 | 在 **`dev`** 空闲会话点击（或先点 `ai-im-test` 右上角「重启」） |
| **`运行自动化自测`** | 在 `E:\git\AI-IM` 执行 `python -m unittest -v` | 在 **`dev`** 等空闲会话点击（不要在跑着 `:9000` 的会话里点） |
| **`查看仓库改动`** | 查看 `E:\git\AI-IM` 的 `git status -s` | 在 **`dev`** 等空闲会话点击 |

### 本地测试环境访问入口（`智能客服平台 V1.0`）
启动 `启动测试环境 (9000)` 后即可在浏览器验收：
- **客户在线咨询页**：`http://127.0.0.1:9000/`
- **人工坐席工作台**：`http://127.0.0.1:9000/agent`（测试管理员登录密钥：`ai-im-test-admin-2026`）
- **业务管理后台**：`http://127.0.0.1:9000/office`

![本地测试环境：回音助手 · 客户在线咨询页 (:9000/)](screenshots/10_test_env_customer.png)

![本地测试环境：人工坐席工作台登录页 (:9000/agent)](screenshots/10b_test_env_agent.png)


---

## 七、MCP 开放平台（外部 AI 工具联动）

如果你平时在本地 **Cursor / Claude Code / Codex** 中直接开发，也可以进入 **「AI 执行与节点 → MCP 接入」** 签发只读或读写 MCP Key，复制客户端 JSON 配置接入平台内置的 **45 个实时工具**（支持 Streamable HTTP `/mcp/v1` 与 SSE `/mcp/v1/sse`；所有复制按钮均已兼容 HTTP 站点剪贴板）：

![MCP 服务开放平台（Spec 2025-06-18 / 45 个实时工具）](screenshots/11_mcp.png)

---

## 八、日常运维与常见问题排查（FAQ）

### 1. 服务器常用运维命令（SSH 登录 `<YOUR_SERVER_IP>`）
`bash
# 查看服务运行状态
systemctl status aidev-server

# 重启控制面服务（本地 Agent 会自动重连，不会打断正在跑的 Codex）
systemctl restart aidev-server

# 查看服务端实时日志
journalctl -u aidev-server -f

# 备份 SQLite 数据库（建议定期执行）
cp /opt/ai-dev-platform/data/platform.db /opt/ai-dev-platform/data/platform.db.bak.$(date +%F)
`

### 2. 常见踩坑与已解决事项速查

| 现象 | 原因 | 处理方式 |
| :--- | :--- | :--- |
| **SSH 连 `<YOUR_SERVER_IP>:22` 秒断** | 本机 Clash Verge TUN 劫持 22 端口到代理节点 | 已在 Clash Verge 订阅规则中添加前置直连：`IP-CIDR,<YOUR_SERVER_IP>/32,DIRECT,no-resolve`（换订阅时记得同步加上） |
| **SmartChat 对话超过 15 轮突然一直转圈** | 上游 `codex-http` 长上下文（30KB+）响应挂起 | 点击右下角 **「停止生成」** 后点 **「重试上一轮」**，或切换顶部模型 / 新开会话继续 |
| **WebTerm 点击预设脚本没反应** | 目标会话前台正运行常驻进程（如 `:9000` 服务）占着 stdin | 切换到空闲会话（如 `dev`）执行测试/Git 预设，或先点「重启」再启动新服务 |
| **点完「进入开发」AI 没自动启动** | 项目未开启「进入开发自动触发工作流」或本机 `aidev-agent.exe` 未在线 | 到「项目管理 → 编辑」确认开关已开启，并确认本机已运行 `start-agent.ps1` |
| **公网 HTTP 安全性提醒** | 当前使用 `http://<YOUR_SERVER_IP>:8080` 明文访问 | 正式团队长期使用时，建议绑定域名并挂到服务器现有 Caddy（443）开启 HTTPS，同时将 `config.yaml` 中 `cookie_secure` 设为 `true` |
