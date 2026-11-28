# Session Manager

基于原生 Go 桌面 UI 框架 [MyGo](https://github.com/egoist/mygo) 构建的独立本地 AI 会话管理器，完整移植并独立封装了 CC Switch 的会话管理模块。纯 Go 实现（`CGO_ENABLED=0`），零 WebView/Electron 运行时依赖，启动快速、内存占用低。

![Session Manager 主界面](docs/screenshots/app.png)

## 核心功能

- **17 个主流 AI 编程工具统一管理**：并发扫描本地会话记录，左侧来源栏按原色品牌图标与会话数自动分组展示。
- **双维度分组与即时筛选**：支持按**工作目录（项目）**或**时间（今天 / 昨天 / 本周 / 更早）**分组，支持关键词元数据即时过滤。
- **本地 SQLite FTS5 正文全文检索**：纯 Go SQLite（`modernc.org/sqlite`）驱动，支持增量指纹索引、trigram 全文检索、短词 LIKE 回退、片段高亮与点击直达对应消息。
- **高可读性会话阅读器**：
  - 按对话轮次（Turn）组织，原生渲染 Markdown、思考过程、工具调用时间线与代码 Diff（`editor.DiffView`）。
  - 支持「全部 / 仅对话 / 仅改动」视图筛选、展开过程、系统注入切换及会话内查找（`Ctrl/Cmd+F`）。
  - 左侧悬浮鱼眼对话目录刻度条（实时指针追踪 + 悬停预览卡片 + 点击跳转）及底部居中悬浮「跳到最新内容」按钮。
- **一键在终端中恢复**：识别系统终端（Windows Terminal / PowerShell 7 / Windows PowerShell / CMD / macOS Terminal / iTerm2 / Linux 终端），一键启动或复制恢复命令与「进入目录并恢复」命令。
- **安全删除与导出**：支持单条/批量删除并附带根目录越界校验与清理后果提示，防止误删；支持将完整会话或单轮对话导出/复制为 Markdown。
- **原生桌面体验**：支持跟随系统 / 浅色 / 深色主题，Windows/Linux 下采用隐藏系统标题栏 + 内嵌窗口控制按钮。

## 支持的会话来源（17 个）

| 应用 | 默认扫描路径 | 终端恢复 | 应用内删除 |
| --- | --- | :---: | :---: |
| **Claude Code** | `~/.claude/projects` | 支持 | 支持（含同名附属目录） |
| **Codex** | `~/.codex/sessions`, `~/.codex/archived_sessions` | 支持 | 支持 |
| **Antigravity** | `~/.gemini/antigravity{,-cli,-acp}/brain/<id>/.system_generated/logs` | 支持 | 支持 |
| **OpenCode** | `~/.local/share/opencode`（SQLite V1/V2 & JSON） | 支持 | 支持 |
| **Gemini CLI** | `~/.gemini/tmp/<project>/chats` | 支持 | 支持 |
| **Hermes** | `~/.hermes/state.db`, `~/.hermes/sessions` | — | 支持 |
| **Pi** | `~/.pi/agent/sessions` | 支持 | 支持 |
| **Oh My Pi** | `~/.omp/agent/sessions` | 支持 | 支持 |
| **Grok Build** | `~/.grok/sessions`, `~/.grok/archived_sessions` | 支持 | 支持 |
| **OpenClaw** | `~/.openclaw/agents/<agent>/sessions` | — | 支持 |
| **Kimi Code** | `~/.kimi-code/sessions` | 支持 | 支持 |
| **MiniMax Code** | `~/.minimax` | 支持 | 原生客户端管理 |
| **CodeBuddy** | `~/.codebuddy/projects` | 支持 | 原生客户端管理 |
| **WorkBuddy** | `~/.workbuddy/projects` | — | 原生客户端管理 |
| **DeepSeek Harness** | `~/.dsh/sessions/<project>/<session>/session.v*.jsonl[.zstd]` | — | 原生客户端管理 |
| **GitHub Copilot CLI** | `~/.copilot/session-state` | 支持 | 原生客户端管理 |
| **ZCode** | `~/.zcode/cli/db/db.sqlite` | — | 原生客户端管理 |

> 可在应用左下角点击 **「会话记录在哪里…」** 查看所有默认路径与本机实际命中状态。

## 快速开始

### 环境要求

- Go `1.27+`（参见 [go.mod](go.mod)）
- 无需 C 编译器（全程支持 `CGO_ENABLED=0`）

### 运行与构建

```bash
# 直接运行
go run .

# 纯 Go 编译二进制
CGO_ENABLED=0 go build ./...

# 使用 MyGo CLI 打包桌面应用（读取 mygo.json 与 resources/icon.png）
go tool mygo build

# 使用 Inno Setup 6 构建 Windows 安装包（输出到 build/installer/）
.\scripts\build-installer.ps1
```

> 如需单独执行 Inno Setup 编译（已先运行 `go tool mygo build -skip-installer`）：
>
> ```powershell
> & "C:\Program Files (x86)\Inno Setup 6\ISCC.exe" installer\setup.iss
> ```

### 测试与静态检查

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 -v ./...
go tool mygo vet .
```

## 快捷键

| 快捷键 | 功能 |
| --- | --- |
| `Ctrl/Cmd + F` | 在当前会话内查找 |
| `Ctrl/Cmd + R` | 刷新并重新扫描本地会话 |

## 目录结构

```text
session_manager_mygo/
├── main.go                     # 应用入口、窗口与标题栏配置、生命周期管理
├── main_test.go                # 无头 UI 交互流程与异步偏好持久化测试
├── mygo.json                   # MyGo 打包配置与应用元数据
├── installer/setup.iss         # Inno Setup 6 Windows 安装包脚本
├── scripts/build-installer.ps1 # Windows 一键编译并生成安装包脚本
├── docs/screenshots/app.png    # 应用界面截图
├── resources/                  # 打包图标（icon.png / icon.ico）
└── internal/
    ├── session/                # 会话扫描、17 工具解析器、LRU 缓存、FTS5 全文检索、Diff/Markdown 导出、终端启动
    └── ui/                     # MyGo 原生三栏界面、原色品牌图标资源、悬浮鱼眼目录、弹窗与设置
```
