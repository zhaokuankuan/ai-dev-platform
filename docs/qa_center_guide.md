# 质量与测试中心（QA Center）使用指南

`ai-dev-platform` 内置完整的 **测试资料库 + 原生自动化测试执行引擎 + Playwright E2E 视觉截图验收 + 冒烟质量门禁**，支持将项目测试资产结构化沉淀，并与需求流转、测试环境重启和 AI 自动修复深度闭环。

---

## 一、核心架构与自动化闭环

```mermaid
flowchart LR
    A["需求正文 / Git Diff"] -->|"AI 一键生成 / MCP 沉淀"| B["测试资料库（套件 + 用例 + 账号/夹具）"]
    C["AI 开发完成 → 自动重启测试环境 → 探针 200 OK"] --> D["冒烟质量门禁自动触发"]
    B --> D
    D --> E["L1 API 接口断言链（Agent Go 原生引擎）"]
    D --> F["L2 单元测试 CLI（unittest / pytest / go test）"]
    D --> G["L3 UI E2E（Playwright 无头浏览器 + 真机截图）"]
    E & F & G --> H["测试运行报告（TestRun + 需求验收报告）"]
    H -->|"全部通过"| I["看板标绿 + 附带 E2E 截图供快速验收"]
    H -->|"存在失败"| J["一键回传失败用例日志给 AI 自动修复"]
```

---

## 二、测试资料库（Test Repository）

进入左侧菜单 **「项目交付 → 质量与测试中心」**，按项目独立管理以下资产：

### 1. 测试套件与用例库（4 种用例类型）
- **套件分类**：可按功能模块创建套件，勾选 **「标记为 P0 冒烟回归套件」** 后，测试环境就绪门禁将自动执行该套件及所有 `P0` 用例。
- **支持 4 类结构化用例**：

#### ① `api`（零依赖 API 接口自动化）
由本地执行节点 `aidev-agent` 原生执行，自动绕过本机系统代理直连内网/本地服务，同一套件内自动共享 Cookie 并按顺序传递提取的变量（如登录 `{{token}}`）：

```json
{
  "method": "POST",
  "url": "/api/auth/login",
  "headers": {
    "Content-Type": "application/json"
  },
  "body": "{\"username\":\"{{admin.username}}\",\"password\":\"{{admin.password}}\"}",
  "extract": [
    { "name": "token", "source": "json", "path": "token" }
  ],
  "assertions": [
    { "type": "status", "expected": "200" },
    { "type": "json_eq", "target": "user.role", "expected": "admin" },
    { "type": "json_not_empty", "target": "token" },
    { "type": "latency_lt", "expected": "2000" }
  ]
}
```

- **支持的变量提取 `source`**：`json`（点路径如 `user.id`、`items.0.name`）、`header`、`regex`。
- **支持的断言 `type`**：`status`（具体状态码或 `2xx`）、`json_eq`、`json_exists`、`json_not_empty`、`contains`、`not_contains`、`latency_lt`（毫秒上限）。

#### ② `unit`（单元测试 CLI 执行器）
在项目 `local_workdir` 中执行命令，自动解析 Python `unittest` / `pytest` / `go test` 的通过数、失败数与跳过数：

```json
{
  "command": "python -m unittest -v",
  "timeout_sec": 120
}
```

#### ③ `e2e`（Playwright 浏览器自动化 + 自动真机截图）
在本地执行节点通过无头 Chromium 真实渲染页面、模拟登录与交互、校验页面文案与路由，并自动将截图上传到云端服务端持久化保存（支持在测试报告和需求「验收报告」中点击放大预览）：

```json
{
  "steps": [
    { "action": "goto", "value": "/login", "name": "打开统一登录页" },
    { "action": "screenshot", "value": "01_login_page", "name": "登录页截图" },
    { "action": "fill", "selector": "input[name=\"username\"]", "value": "{{admin.username}}", "name": "输入账号" },
    { "action": "fill", "selector": "input[name=\"password\"]", "value": "{{admin.password}}", "name": "输入密码" },
    { "action": "click", "selector": "button[type=\"submit\"]", "name": "点击登录" },
    { "action": "wait", "value": "1200", "name": "等待页面跳转" },
    { "action": "assert_text", "value": "监控大屏", "name": "校验页面文案" },
    { "action": "screenshot", "value": "02_dashboard", "name": "验收页面截图" }
  ]
}
```

- **支持的 `action`**：`goto`、`fill`、`click`、`wait`（毫秒或等待 `selector` 可见）、`assert_text`、`assert_url`、`screenshot`。
- 节点环境要求：执行节点机器已安装 Python Playwright（`pip install playwright && playwright install chromium`）。

#### ④ `manual`（人工验收检查清单）
存放需要人工目视/体验确认的验收项 Checklist，不阻塞自动化执行。

---

### 2. 测试资料与账号夹具库（Fixtures）
在 **「测试资料与账号夹具库」Tab** 中集中维护项目的 4 类测试资料：
- `account`（测试账号池，如 `key=admin`，内容 `{"username":"admin","password":"admin123"}`）
- `env`（环境变量，如 `key=base_url`，内容 `http://127.0.0.1:9000`）
- `dataset`（种子测试数据 JSON / SQL）
- `doc`（页面路径与接口契约文档）

**双重自动复用**：
1. 在 API / E2E 用例中直接用 `{{key}}` 或 `{{key.field}}`（如 `{{admin.username}}`）自动替换；
2. 触发 AI 开发工作流时自动通过 `{{test_fixtures}}` 注入 Prompt，让 AI 写代码和写测试时不再盲猜测试账号和数据结构。

---

## 三、AI 一键生成用例与 MCP 协同

1. **AI 一键生成用例**：
   - 在测试中心点击 **「AI 一键生成用例」**，选择目标需求（可选）与写入套件，平台大模型会结合项目开发规范、测试夹具与需求全文，自动生成 4~6 条 `api / unit / e2e / manual` 用例直接入库。
2. **MCP 测试资料库工具（供 `agy` / `codex` / `claude` 调用）**：
   - `list_test_cases`：查询项目已有套件与测试用例
   - `upsert_test_case`：开发完新功能后直接将回归用例沉淀回平台资料库
   - `get_test_fixtures`：读取项目测试账号、环境变量与接口契约
   - `submit_test_report`：提交结构化自测报告到需求「验收报告」页

---

## 四、冒烟质量门禁与失败一键回传 AI 修复

1. **开启冒烟质量门禁**：
   - 在 **「质量与测试中心」顶部** 或 **「项目管理 → 编辑项目」** 中打开 **「测试环境就绪自动执行冒烟回归」**（`auto_smoke_test`）。
   - 此后每当需求开发完成 → 自动重启测试环境 → 健康探针返回 `200 OK`，平台将自动触发该项目的 P0 冒烟套件，并把通过率与 Playwright E2E 截图自动写入该需求的 **「验收报告」Tab**。
2. **失败一键回传 AI 自动修复**：
   - 若自动化回归中出现任何失败用例，在 **「执行报告与 E2E 截图」** 详情页点击 **「失败用例一键回传 AI 自动修复」**：
     - 已关联需求的：自动把失败断言、响应快照和输出日志追加为需求补充说明，退回开发中并立即启动修复工作流；
     - 未关联需求的：自动创建一条「Bug 修复」需求并立即启动 AI 修复。
3. **新需求进入「待测试」自动长出新用例（融合真实 Git Diff + 待审隔离防污染）**：
   - 在 **「质量与测试中心」顶部** 或 **「项目管理 → 编辑项目」** 开启 **「新需求进待测试自动长用例」**（`auto_gen_test_cases`）。
   - 需求开发完进入「待测试」后，平台会后台异步读取本次需求的 **真实代码变更（Git Diff）+ 全景 PRD + 测试夹具库**，自动生成 2~4 条带 `AI 待审 (pending)` 标记的新用例并立即执行本需求专项验证与真机截图（**自动与 P0 冒烟套件隔离，绝不污染门禁**）。
   - 返工后再次进入「待测试」时自动幂等复用已有专项用例，不重复生成。
   - 若 AI 用例因路径/字段偏差导致失败，可在执行报告单条失败记录上点击 **「AI 校准用例」**，由大模型依据真实响应自动修复断言配置并复测。
   - 验收通过时，在 **「测试确认通过」** 弹窗中勾选 **「将本需求已生成的 AI 待审用例晋升为正式回归用例」**（可选同步加入 P0 冒烟套件），或在测试中心用例表点击 **「晋升正式」**，让回归资产持续沉淀。
