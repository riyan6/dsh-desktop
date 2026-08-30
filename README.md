# DSH Desktop

DSH Desktop 是一个跨平台（Windows 10/11、macOS Intel、macOS Apple Silicon）的
桌面客户端，用 [Wails v3](https://v3.wails.io) 开发，本质上是 DSH Web UI 的
原生 WebView 容器。

不需要手动打开终端执行 `dsh web`，也不需要自己敲 `localhost` 地址：
双击打开 DSH Desktop，应用会自动检测 dsh、启动 `dsh web`（如果没在运行），
并在自己的窗口里直接显示 DSH Web 页面。

## 运行逻辑

```
DSH Desktop (Wails 原生窗口)
        ↓
检查 dsh 是否安装
        ↓
检查 127.0.0.1:3080 是否有 HTTP 服务
        ↓
未运行 → 显示启动页面（点击"启动 DSH"）
已运行 → WebView 直接显示 DSH Web 页面
```

关键行为：

- dsh 未安装：显示"未检测到 DSH"，提供"重新检测"按钮，**不会**执行任何启动操作。
- dsh 已安装但未运行：显示"启动 DSH"按钮，点击后在后台执行 `dsh web`，
  等待 HTTP 服务就绪（最多 60 秒，每 250ms 探测一次；超时后进程保留、后台继续轮询，
  就绪后自动进入界面；等待期间重复点击/重试不会拉起第二个进程），然后把同一个窗口
  导航到 DSH 页面。
- dsh web 已经在 Terminal 里运行：应用启动时直接显示 DSH 页面，不会启动
  第二个进程。
- 应用退出时**只**终止自己启动的 dsh 进程；外部（Terminal）启动的 dsh 不受影响。
- 从 dsh 输出解析出的 URL 只允许 loopback（`127.0.0.1` / `localhost` / `::1`），
  杜绝 WebView 被导航到任意网站。

## 应用设置（托盘）

系统托盘菜单提供 **"应用设置"** 入口，点击会弹出独立的设置窗口：

- **DSH 启动命令**（第一项设置）：显示并编辑拉起 DSH 的完整命令，默认
  `dsh web`。第一个词是程序名（`dsh` 走检测规则，其它裸名走 PATH，也可以
  写完整路径），其余作为参数原样传递。命令里的 `--port` 会同步改变就绪
  探测地址（如 `dsh web --port 3000` → 探测 `http://127.0.0.1:3000/`），
  保证"已在运行"检测对自定义端口同样正确。
- 设置持久化在用户配置目录（Windows `%AppData%\dsh-desktop\settings.json`，
  macOS `~/Library/Application Support/dsh-desktop/settings.json`），保存后
  下次启动 DSH 时生效；配置损坏或缺失时自动回退默认值。

## 技术栈

| 部分 | 技术 |
| ---- | ---- |
| 桌面框架 | Wails v3 (`github.com/wailsapp/wails/v3/...`) |
| 后端 | Go（标准库为主：os/exec、net/http、net/url、regexp、sync、time） |
| 前端 | Vanilla TypeScript + Vite + HTML + CSS |
| UI 库 | 无（纯 CSS，系统字体，浅色 DSH 风格主题） |

不使用 React / Vue / Svelte / Electron / Tauri / iframe / 反向代理。

## 依赖环境

| 依赖 | 说明 |
| ---- | ---- |
| Go | 1.22+（推荐 1.25） |
| Node.js | 18+（推荐 20/22 LTS），用于前端构建 |
| npm | 随 Node.js 安装 |
| Wails v3 CLI | `go install github.com/wailsapp/wails/v3/cmd/wails3@latest` |
| dsh | DSH 命令行程序（需要安装并能在终端运行 `dsh`） |

### Windows 额外依赖

- [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)
  （Windows 10/11 一般自带；应用启动时若缺失会提示）。
- C 编译器（仅当需要 `go test -race` 时才需要；普通构建不需要）。

### macOS 额外依赖

- Xcode Command Line Tools：`xcode-select --install`
- dsh 建议通过 Homebrew 安装：
  - Apple Silicon：`/opt/homebrew/bin/dsh`
  - Intel：`/usr/local/bin/dsh`

## Wails 安装

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@latest
```

验证：

```bash
wails3 version
# 期望输出: wails v3 - The Wails3 CLI（版本号 v3.x）
```

## 开发

### 1. 安装前端依赖

```bash
cd frontend
npm install
cd ..
```

### 2. 环境自检

```bash
wails3 doctor
```

### 3. 生成 bindings（改了 Go Service 方法后需要重新生成）

```bash
wails3 generate bindings
```

生成位置：`frontend/bindings/`（自动生成，不要手工编辑）。

### 4. 开发模式（热重载）

```bash
wails3 dev
```

开发模式下前端由 Vite dev server 提供（默认端口 9245），Go 代码改动会触发重建。

### 5. 单元测试 / 静态检查

```bash
go fmt ./...
go vet ./...
go test ./...
```

`go test -race ./...` 需要 CGO 与 C 编译器（Windows 上安装 gcc 或使用
WSL；macOS 上安装 Xcode CLT 即可）。

### 6. 生产构建

```bash
wails3 build
```

- Windows：输出 `bin/dsh-desktop.exe`（windows/amd64）。
- macOS：输出 `bin/DSH Desktop.app`（当前架构；要出 universal 请见下文）。

### 7. 打包（生成安装包）

```bash
wails3 package
```

## macOS 构建说明

在 macOS 上构建并打包：

```bash
# Apple Silicon
wails3 build
# 生成 .app: bin/DSH Desktop.app

# Intel
GOOS=darwin GOARCH=amd64 wails3 build

# Universal（需要先分别构建 arm64/amd64，再用 lipo 合并，或使用 CI 双架构构建）
```

macOS `.app` 的 `Info.plist` 已配置最小范围的 ATS：

```xml
<key>NSAppTransportSecurity</key>
<dict>
    <key>NSAllowsLocalNetworking</key>
    <true/>
</dict>
```

只放开本地网络（loopback HTTP），没有全局 `NSAllowsArbitraryLoads`。
开发和发布两套 plist（`Info.dev.plist` / `Info.plist`）均已配置。

## DSH_PATH 环境变量

如果 dsh 不在 PATH 中（或 macOS Finder 启动的 GUI 应用找不到它），可以设置
`DSH_PATH` 指向 dsh 的绝对路径：

```bash
# macOS (zsh)
echo 'export DSH_PATH=/opt/homebrew/bin/dsh' >> ~/.zshrc

# Windows (PowerShell 用户级)
[Environment]::SetEnvironmentVariable('DSH_PATH', 'C:\path\to\dsh.cmd', 'User')
```

> macOS 注意：从 Finder 双击 `.app` 启动时，应用**不会**继承你在终端里配置的
> PATH。应用已经内置了常见路径探测（`/opt/homebrew/bin`、`/usr/local/bin`、
> `~/.local/bin`、`~/bin`），一般无需额外配置；若 dsh 装在其它位置，请用
> `DSH_PATH` 显式指定。

## 常见问题

### macOS：Finder 双击 .app 提示"无法打开"或找不到 dsh

1. 确认 dsh 已安装：`which dsh`
2. 确认路径在常见位置之一，或设置 `DSH_PATH`
3. 如果从网上下载的 .app 被 Gatekeeper 拦截：`xattr -dr com.apple.quarantine "DSH Desktop.app"`

### Windows：提示缺少 WebView2 Runtime

到微软官网安装 [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)。

### 应用显示"未检测到 DSH"

1. 在终端确认 `dsh` 能运行（`dsh --help` 之类）。
2. 若 dsh 是 npm 全局安装的 shim（如 `dsh.cmd` / `dsh.ps1`），应用能通过
   PATH 找到 `.cmd` 变体；若不在 PATH，设置 `DSH_PATH`。
3. 点击页面上的"重新检测"。

### 端口 3080 被其它程序占用

应用只判断 `http://127.0.0.1:3080/` 是否有 HTTP 服务响应，因此理论上有
可能把其它恰好占用 3080 的服务当作 DSH（当前版本没有更可靠的识别手段）。
请确保 3080 端口只被 DSH 使用。

### 如何测试"已经运行的 DSH"

1. 先在终端启动：`dsh web`
2. 再打开 DSH Desktop：应直接显示 DSH 页面，且不启动第二个进程。
3. 关闭 DSH Desktop：**不应**杀掉你在终端启动的 dsh（终端里的 dsh 继续运行）。

### 如何测试"应用自动启动 DSH"

1. 确保终端里没有运行 `dsh web`。
2. 打开 DSH Desktop：显示"DSH Web 尚未运行"。
3. 点击"启动 DSH"：按钮变"正在启动..."，等待数秒后窗口自动变成 DSH 页面。
4. 关闭 DSH Desktop：应用会终止它自己启动的 dsh（用任务管理器确认没有残留）。

## 项目结构

```text
dsh-desktop/
├── main.go                 # 入口：初始化顺序见 dev.md §24
├── dsh_service.go          # DSHService：状态机、StartDSH、退出清理
├── settings.go             # SettingsStore：设置持久化（settings.json）
├── settings_service.go     # SettingsService：暴露 GetSettings/SaveSettings
├── launch_command.go       # 启动命令解析、程序解析、探测 URL 推导
├── dsh_detect.go           # findDSHExecutable 通用逻辑
├── dsh_detect_windows.go   # Windows 变体检测
├── dsh_detect_darwin.go    # macOS 常见路径 + shell 查询
├── dsh_probe.go            # HTTP probe
├── process_windows.go      # Windows 进程启动/清理
├── process_darwin.go       # macOS 进程组/SIGTERM/SIGKILL
├── safe_buffer.go          # 线程安全日志缓冲
├── dsh_output.go           # 从 dsh 输出解析 URL
├── dsh_url.go              # URL 校验/loopback 安全
├── dsh_errors.go           # 错误定义
├── *_test.go               # 单元测试
├── go.mod / go.sum
├── Taskfile.yml
├── frontend/
│   ├── index.html
│   ├── package.json / tsconfig.json / vite.config.ts
│   ├── src/main.ts         # bootstrap 页面逻辑
│   ├── src/style.css
│   └── bindings/           # wails3 generate bindings 自动生成
└── build/
    ├── config.yml
    ├── appicon.png / appicon.icon
    ├── darwin/  (Info.plist / Info.dev.plist 含 ATS Local Networking)
    └── windows/ (info.json / manifest)
```

## 测试清单（人工验收）

- [ ] Windows：dsh 未安装 → 显示未检测到，无启动按钮
- [ ] Windows：dsh 已安装未启动 → 点击启动，无 cmd 黑框，窗口变为 DSH 页面
- [ ] Windows：dsh 已在 Terminal 运行 → 直接显示 DSH 页面
- [ ] Windows：退出应用只终止自己启动的 dsh
- [ ] Windows：托盘"应用设置"打开设置窗口，修改启动命令（含 --port）后下次启动生效
- [ ] macOS Apple Silicon：Finder 双击 .app 能发现 /opt/homebrew/bin/dsh
- [ ] macOS Intel：Finder 双击 .app 能发现 /usr/local/bin/dsh
- [ ] macOS：WKWebView 能访问 http://127.0.0.1:3080/
