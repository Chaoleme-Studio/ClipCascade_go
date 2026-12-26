<div align="center">

<img src="_docs/screenshots/app-icon.png" alt="ClipCascade Go" width="84" />

# ClipCascade Go

**自托管、跨平台、端到端加密的实时剪贴板与文件同步系统**

<sub>macOS · Windows · Linux · Android · Web — 复制即同步，让多设备协作接近本机体验</sub>

<p>
  <a href="https://github.com/Chaoleme-Studio/ClipCascade_go/releases"><img src="https://img.shields.io/badge/Release-v2.10-2563EB?style=flat-square&logo=github" alt="Release v2.10" /></a>
  <img src="https://img.shields.io/badge/Go-1.23+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.23+" />
  <img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20Android%20%7C%20Web-0F172A?style=flat-square" alt="Platforms" />
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache--2.0-059669?style=flat-square" alt="Apache-2.0" /></a>
  <a href="README_en.md"><img src="https://img.shields.io/badge/Language-English-475569?style=flat-square" alt="English" /></a>
</p>

<p>
  <a href="#v210-重点修复与更新">v2.10 修复亮点</a> ·
  <a href="#界面预览">界面预览</a> ·
  <a href="#系统架构">系统架构</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#当前技术实现">技术实现</a> ·
  <a href="_docs/changelogs/CHANGELOG-2.10.md">更新日志</a>
</p>

<br />

<img src="_docs/screenshots/hero-preview.png" alt="ClipCascade Go 多端协同预览" width="92%" />

</div>

<br />

> **定位**：不是"再造一个聊天工具"，而是以系统剪贴板为核心，解决 macOS、Windows、Linux 与 Android 之间文本、截图、文件反复中转的割裂体验。自部署、零依赖第三方云服务，数据始终掌握在自己手里。

## v2.10 重点修复与更新

> 针对长期反馈的**手机端不稳定、国内 App 链接不触发、后台假断线、复制延迟高、APK 无法直装**等核心痛点进行了全链路排查与修复（详见 [CHANGELOG-2.10.md](_docs/changelogs/CHANGELOG-2.10.md)）：

- **快手等国内 App 复制识别修复**：扩展 Android 无障碍复制按钮匹配（兼容「复制主页链接 / 复制口令 / 复制快手号 / 复制分享链接 / 拷贝链接」等）与中文提示正则，启用受限浅层窗口节点检查以识别分享面板组件，同时排除输入框与输入法包名避免键盘跳动。
- **复制延迟大幅收敛（2.45s → ~800ms 内）**：后台悬浮窗新增 `onWindowFocusChanged` 毫秒级焦点回调与短间隔提前试读，Toast/点击触发延迟降至 `60ms / 150ms`，失效连接写超时缩至 `2s`。
- **彻底解决长期后台假断线与重连风暴**：移动端引擎心跳与读超时调整为 `20s / 90s`，修复网络回调初次注册误杀健康连接，新增亮屏解锁自动唤醒重连、`onResume()` 连接保活与切回前台自动去重补同步。
- **消除静默丢包与权限错位**：E2EE 密钥不匹配或解密失败直接在界面显式告警；重装 APK 后系统无障碍假开启自动识别并提示「去修复」；历史记录保留完整全文并修复点击回填时的回环重发。
- **放宽文件限制 & 修复 APK 直接安装**：支持带参数 MIME 文本分享及超 25 MiB 文件自动转入按需延迟传输；补齐 `REQUEST_INSTALL_PACKAGES` 权限与标准 `.apk` MIME 类型，点击已下载 APK 直接唤起系统安装器而不再跳转浏览器。
- **Android UI 与交互打磨**：修复 `MaterialButton` 默认阴影导致的按钮四角发灰/发黑残影，统一保活与权限按钮样式；修复切回「剪贴板」Tab 列表不刷新的问题；首页与常驻通知栏新增一键「发送剪贴板」及「发文件 / 图片」。
- **服务端僵尸连接清理 & 桌面端协议补齐**：`WSHub` 与 `P2PSignaling` 补齐 10s 写超时、180s 读超时 + Ping/Pong 续期与写失败自动断开；桌面端大文件 `TypeFileOffer` 补齐 `MessageUUID / DeviceID / TimestampMs` 元数据，并稳定了 CI 并发测试。

## 核心特性

| 能力 | 说明 |
| --- | --- |
| **实时文本与截图同步** | 复制即同步，macOS / Windows / Linux 均走原生剪贴板接口，支持微信等内存截图直传与像素级防回环去重 |
| **三级文件智能分层** | `≤ 8 MiB` 小文件直传、`8–25 MiB` 自动 HTTP 中转、`> 25 MiB` 登记至 Web 延迟下载，大文件不卡通道 |
| **STOMP + P2P 双通道** | WebSocket STOMP 服务端中转保底，WebRTC DataChannel 点对点并行加速，支持局域网 mDNS 自动发现 |
| **端到端加密（E2EE）** | 可选开启端到端加密，服务端仅转发密文帧；内置管理员 Web 控制台一键管理多用户 |
| **Android 原生常驻保活** | 前台服务 + 无障碍触发 + 悬浮窗极速回读 + 通知栏一键发送，适配 Android 10+ 后台限制 |
| **自动化与 WASI 插件框架** | 内置隔离的 `.wasm` 跨平台插件目录、规则引擎与审计日志，扩展功能不阻塞主同步链路 |
| **独立局域网网页剪贴板** | 附带单二进制 `server-web-clip`，免登录即开即传文本、截图与文件，支持明暗主题与可选口令 |

## 界面预览

### macOS 原生菜单栏面板

全新原生 AppKit 悬浮面板：支持实时搜索、类型筛选（文本 / 图片 / 文件）、`⌘1–9` 快捷键回填、代码/链接/图片/文件富预览与 E2EE 状态指示。

<div align="center">
  <img src="_docs/screenshots/macos-panel.png" alt="macOS 原生菜单栏剪贴板历史面板" width="82%" />
</div>

### Web 控制台 & 自动化插件中心

全新的服务端管理后台与 WASI 插件管理界面，支持明暗主题切换、延迟文件管理、多用户维护与插件状态审计。

| 服务端概览与大文件中转 (`/`) | 自动化插件与审计 (`/plugins`) |
| :---: | :---: |
| <img src="_docs/screenshots/web-console.png" alt="ClipCascade Web 控制台" /> | <img src="_docs/screenshots/web-plugins.png" alt="ClipCascade 自动化插件与审计" /> |

### 独立局域网网页剪贴板 (`server-web-clip`)

无需账号体系，单二进制运行即可在局域网任意浏览器中互传文本、粘贴截图与拖拽分享文件。

<div align="center">
  <img src="_docs/screenshots/web-clip.png" alt="ClipCascade Web 局域网剪贴板" width="88%" />
</div>

## 系统架构

<div align="center">
  <img src="_docs/screenshots/architecture-overview.png" alt="ClipCascade Go 系统架构总览" width="92%" />
</div>

### 支持平台

| 模块 | 支持平台 | 形态与说明 |
| --- | --- | --- |
| **Server** | Linux / macOS / Windows | Go + Fiber 单二进制，内置 SQLite、Web 控制台、mDNS 与 WASI 插件运行时 |
| **Desktop（托盘版）** | macOS / Windows / Linux | 命令行自带原生系统托盘与历史面板（推荐日常使用） |
| **Desktop UI（Fyne）** | macOS / Windows / Linux | 独立图形窗口版，内置局域网服务自动发现，可按需构建 |
| **Android 原生保活版** | Android 8.0+（适配 Android 10+） | Go 同步引擎 + Kotlin 原生前台保活 / 无障碍 / 悬浮窗回读 |
| **Web 网页剪贴板** | Linux / macOS / Windows | 独立单二进制 `server-web-clip`，免账号局域网极速快传 |

## 快速开始

从 [Releases](https://github.com/Chaoleme-Studio/ClipCascade_go/releases) 下载对应平台产物，或通过 `./build-scripts/build.sh all` 本地构建：

```bash
# 1. 启动服务端（默认端口 5008，默认管理员账号 admin / admin123）
./build/clipcascade-server-darwin-arm64

# 2. 启动桌面端并保存配置（支持局域网自动发现，也可手动指定地址）
./build/clipcascade-desktop-darwin-arm64 \
  --server http://127.0.0.1:5008 \
  --username admin --password admin123 --save

# 3. （可选）启动免登录局域网网页剪贴板（默认端口 5009）
./build/clipcascade-web-darwin-arm64
```

> Android 端安装 `ClipCascade-Android-v2.10.apk` 后，填入服务端地址与账号登录，按首页引导完成「无障碍服务 / 悬浮窗 / 忽略电池优化」三项授权即可实现后台自动同步。

---

## 当前技术实现

这一节只描述当前仓库里已经落地的技术方案，便于后续排查平台差异和行为预期。

### 服务端

- 基于 Go + Fiber。
- WebSocket 中转使用类 STOMP 协议。
- 数据库存储使用 GORM + SQLite。
- 局域网自动发现使用 mDNS / Zeroconf。
- 支持管理员 Web 页面直接管理用户。
- 自动化框架默认关闭；开启后可通过规则匹配剪贴板事件，并调用 Go action、白名单命令或 WASI 插件。

### 桌面端传输层

- 主通道：STOMP over WebSocket。
- 辅助通道：P2P WebRTC DataChannel。
- 自动重连：桌面端会在检测到连接断开后立即发起首轮重连，失败后再进入指数退避。
- 当前实现仍以服务端中转为保底，P2P 可用时会并行承载数据。

### 桌面端剪贴板实现

- 文本、图片、文件最终都会归并到统一的业务类型：
  - `text`
  - `image`
  - `file_eager`
  - `file_stub`
- 没有单独的“内存图片”协议类型；截图、位图、应用内图片剪贴板对象都归入 `image`。
- 为避免图片在不同平台来回写入时被系统重编码后触发回环，图片去重已改为“按解码后的像素内容计算哈希”，而不是直接按原始字节做哈希。

### 各平台剪贴板差异

#### macOS

- 使用 `NSPasteboard` 的 CGO 原生调用。
- 通过 `changeCount` 轮询变化，再按优先级读取：
  1. 文件路径
  2. 图片对象
  3. 文本
- 这意味着 macOS 现在可以直接识别很多“内存里的截图图片”，例如微信截图，不需要先粘贴到别的应用再复制。

#### Windows

- 使用系统剪贴板序列号检测变化。
- 文件路径通过 `CF_HDROP` 原生读写；接收远端文件后会写入系统文件剪贴板，支持在资源管理器、聊天窗口等位置直接 `Ctrl+V` 粘贴。
- 文本通过 `CF_UNICODETEXT` 原生读取。
- 图片读取通过 `CF_DIB / CF_DIBV5`，并转换为 PNG 后进入统一的 `image` 同步链路。
- 图片写入会把 PNG/JPEG/WebP/GIF 等远端图片载荷规范化为 Windows 图片剪贴板格式（`CF_DIB`、`CF_DIBV5`、PNG 注册格式），保证 Android 分享图片到 Windows 后仍按图片粘贴，而不是降级成文件路径。
- 这部分是为了补齐“截图直接进入剪贴板但通用库读不到”的场景。

#### Linux

- 剪贴板库更新为 `golang.design/x/clipboard v0.11.0`，程序直接访问系统接口，不再调用 `wl-copy`、`wl-paste` 或 `xclip`。
- 自动探测合成器能力：支持 `ext-data-control` 或 `wlr-data-control` 时优先使用原生 Wayland 事件；其他环境使用已有的 X11/XWayland。不会要求用户切换桌面会话。
- 文件一次性发布 `text/uri-list`、`x-special/gnome-copied-files` 和 `x-special/mate-copied-files`，兼容 KDE、GNOME、DDE/UOS 和 MATE 文件管理器。
- 剪贴板内容由本程序持有，不再为每次写入启动外部属主进程。桌面自带的剪贴板历史管理器仍负责原有历史界面。
- 各桌面的支持范围、必要运行库和可选工具见 [Linux 运行时依赖](#linux-运行时依赖)。

### 当前设计取舍

- 文本与标准图片默认是“复制即同步”。
- 文件不强行全部直传，而是区分小文件直传、中等文件自动 HTTP relay、大文件仅登记到 Web 的延迟下载。
- 文件分级统一为：`<= 8 MiB` 的 `file_eager`、`> 8 MiB 且 <= 25 MiB` 的 HTTP relay、`> 25 MiB 且不超过服务端配置上限` 的 deferred 登记。
- Android 无法可靠地把文件写入系统剪贴板，因此接收文件只进入应用历史：`file_eager` 只保留最近一个临时副本，`file_offer` 只保留下载元数据，用户点击后统一保存到公共 `Download` 目录。
- Android 接收图片会在应用内预览，点击保存后写入公共 `Download` 目录。临时缓存不启动定时任务，也不额外持有唤醒锁。
- 对截图类内容，当前策略仍然是直接按图片同步，而不是要求用户“先粘贴再复制”。
- 如果某个平台的截图工具把内容放进了非标准私有格式，仍可能需要继续补平台适配，这属于剪贴板读取层问题，不是协议层新增类型。

## Web 网页剪贴板（server-web-clip）

不依赖 ClipCascade 账号体系，独立运行，适合局域网内快速传文字和文件。

```bash
./build/clipcascade-web-darwin-arm64
```

启动后打印数据路径和访问地址：

```
  database : /path/to/binary/data.db
  uploads  : /path/to/binary/uploads/
  ➜  http://localhost:5009/
```

**命令行参数：**

```bash
./build/clipcascade-web-darwin-arm64 -p 9000
# 或
./build/clipcascade-web-darwin-arm64 --port 9000
```

**环境变量（命令行参数优先级更高）：**

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `WEBCLIP_PORT` | `5009` | 端口，占用自动+1 |
| `WEBCLIP_DB_PATH` | 二进制目录/data.db | 数据库路径 |
| `WEBCLIP_UPLOAD_DIR` | 二进制目录/uploads | 上传目录 |
| `WEBCLIP_PASSWORD` | 空 | 设置后全站启用访问口令 |

构建：

```bash
./build-scripts/build.sh web-clip-cross
```

产物：`build/clipcascade-web-{os}-{arch}`

## 执行构建

### 1) 一键构建

```bash
./build-scripts/build.sh all
```

`all` 会构建服务端、Web 剪贴板、官方插件，以及 macOS、Windows、Linux 的命令行桌面端。每个平台的命令行程序本身就包含托盘，无需另一个托盘程序。原有图形版和移动端需要单独构建。

说明：

- macOS 桌面端需要在有 Xcode SDK 的 macOS 主机上构建，Linux 桌面端需要运行中的 Docker。
- 如需构建原有图形版，可使用 `desktop-ui` 或 `desktop-ui-cross`；Windows 图形版可以使用 MinGW 交叉编译，或使用 Docker 和已安装的 `fyne-cross`。
- 某个平台缺少构建环境或构建失败时，脚本会继续其他目标并最终返回失败，避免将不完整的产物误认为全部成功。
- Debian 归档源不可达时，可通过 `DEBIAN_ARCHIVE_URL` 和 `DEBIAN_SECURITY_ARCHIVE_URL` 指定镜像；特殊 Docker DNS 环境还可用 `CLIPCASCADE_DOCKER_ADD_HOST=域名:IP` 指定地址。

### 2) 启动服务端

```bash
./build/clipcascade-server-darwin-arm64
```

默认账号：`admin / admin123`

### 3) 启动桌面端

首次保存配置：

```bash
./build/clipcascade-desktop-darwin-arm64 --server http://127.0.0.1:5008 --username admin --password admin123 --save
```

调试日志：

```bash
./build/clipcascade-desktop-darwin-arm64 --debug
```

临时发送过滤（仅本次运行生效，不写入配置）：

```bash
./build/clipcascade-desktop-darwin-arm64 --send-filter=text,file
```

`--send-filter` 可选值：`all`(默认)、`none`、`text`、`image`（截图，不是文件）、`file`，支持逗号组合（如 `text,file`）。

Windows 上使用 `clipcascade-desktop-windows-amd64.exe`，该命令行程序本身就带系统托盘。

macOS 和 Windows 桌面端可以点击状态栏或系统托盘中的 ClipCascade 图标查看剪贴板历史。面板显示最近 20 条，支持搜索、鼠标悬停预览、方向键选择和回车复制；Connect、Disconnect 和 Quit 也在面板中。图形版原有窗口可从托盘菜单打开。

桌面历史保存在本机，默认保留最近 50 条。运行期间即使未连接服务器，本机复制的内容也会记录。新记录保留完整文本和图片，旧版只保存过摘要的文本仍显示为摘要。文件记录显示文件信息，接收的文件按原有文件传输流程使用。

日志体积口径说明（客户端 vs 服务端）：

- 默认启用 E2EE 时，客户端日志中的“大小”是明文 payload 的估算大小。
- 服务端日志中的“体积”在 E2EE 场景下通常是加密后帧体（wire body）大小。
- 因此同一条消息在客户端与服务端看到的数值可能不一致，这属于预期行为。
- 若关闭 E2EE，双方更容易出现接近的体积数值。

## 用户管理

- 默认 `signup` 关闭。
- `/signup` 在关闭时会返回 `Signup is disabled`。
- 登录页在 `signup` 关闭时不再显示"Create an account"。

新增用户（无需手调接口）：

1. 管理员登录后打开 `/advance`。
2. 点击 `+ Add User`。
3. 输入用户名和密码即可创建。

## 服务端自动化与插件

自动化默认关闭，不影响现有同步链路。关闭 E2EE 时，服务端可以解析明文文本、URL 和图片元信息；开启 E2EE 时，服务端只能处理 envelope 元数据。

插件采用目录包格式。官方轻量插件优先使用 WASI，因此同一个 `.wasm` 文件可跨 Linux、macOS、Windows 运行；重型本地能力继续通过 `run_command` 白名单调用外部程序。

```text
plugins/
  content-redact/
    clipcascade.plugin.jsonc
    README.md
    content-redact.wasm
```

`clipcascade.plugin.jsonc` 示例：

```jsonc
{
  // publisher 和 name 共同组成插件唯一 ID: example.content-redact
  "publisher": "example",
  "name": "content-redact",
  // displayName 用于网页插件页展示。
  "displayName": "Content Redaction",
  "description": "Detects and redacts sensitive clipboard text.",
  "version": "0.1.0",
  "license": "MIT",
  // categories 和 keywords 用于搜索、筛选和后续插件市场展示。
  "categories": ["Automation", "Security"],
  "keywords": ["clipboard", "redact", "privacy"],
  // engines 声明运行时兼容范围。
  "engines": {
    "clipcascade": ">=2.0.0",
    "wasi": "wasip1"
  },
  // activationEvents 只做能力声明，当前不自动注册规则。
  "activationEvents": [
    "onClipboard:text",
    "onCapability:content_redact"
  ],
  // repository 可选；私有插件可以删除这一块。
  "repository": {
    "type": "git",
    "url": "https://github.com/example/content-redact"
  },
  "author": {
    "name": "Example"
  },
  // contributes 预留插件贡献点，当前只展示和记录。
  "contributes": {
    "automation": {
      "capabilities": ["content_redact"],
      "rules": [],
      "commands": []
    }
  },
  // clipcascade 块是本项目专属字段，所有执行入口和资源限制都必须放在这里。
  "clipcascade": {
    "schemaVersion": 1,
    "enabled": true,
    // 第一阶段只支持 WASI，运行时按需加载。
    "entrypoint": { "type": "wasi", "path": "./content-redact.wasm" },
    "capabilities": ["content_redact"],
    // runtime 块控制单次插件调用的超时和输出上限。
    "runtime": { "timeout_seconds": 30, "max_output_bytes": 65536 }
  }
}
```

说明：

- `README.md` 必须存在，用于 Web 插件页展示说明摘要。
- 插件唯一 ID 遵循 VS Code 风格，由 `publisher.name` 组成；manifest 文件中不再允许顶层 `id`。
- `repository` 可选；私有插件可以不提供仓库地址。
- `clipcascade` 块保存平台专属字段；顶层 `entrypoint`、`capabilities`、`runtime`、`enabled` 会被拒绝。
- `plugins/clipcascade.plugin.schema.jsonc` 提供 manifest JSONC Schema，可用于编辑器校验。
- 第一版官方插件只支持 WASI，通过 stdin/stdout 交换机器载荷。
- URL 下载、图片敏感检测、OCR、内容脱敏、结果回填目前只保留插件能力入口和任务结果记录，不内置具体实现。
- 当前官方插件包含 `url-platform-candidate` 和 `secret-detector`；`url-platform-candidate` 当前优先识别抖音、快手平台 URL，后续可扩展更多平台。
- 官方插件功能、触发规则和执行边界见：[ClipCascade 官方插件说明](_docs/official-plugins.md)。
- 管理员登录后可从首页底部进入 `/plugins` 查看当前插件。
- 构建全部官方插件：`./build-scripts/build.sh plugins`，产物在 `build/plugins/`。
- 发布包推荐把 `clipcascade-server` 和 `plugins/` 放在同一级目录；默认 `CC_AUTOMATION_PLUGINS_DIR=./plugins` 按服务端二进制所在目录解析。

## 同步策略（当前设计）

### 文本/图片

- 复制后实时同步。
- 截图、系统位图、Android 分享图片都归为 `image`，接收端写入图片剪贴板；不会为了兼容性改成文件路径粘贴。

### 文件

- 单文件且大小 `<= 8 MiB`：`file_eager` 直传。
- 单文件且大小 `> 8 MiB 且 <= 25 MiB`：自动走 HTTP relay，接收端后台下载后写入本地剪贴板文件路径。
- 单文件且大小 `> 25 MiB 且不超过服务端配置上限`：只登记到服务端 Web 的 deferred 列表，不自动塞进其他设备剪贴板；需要的人在 Web 页面手动请求/下载。
- 多文件或超过上限的文件：继续走 `file_stub` 占位（元信息通知）。

Android 原生端的接收行为：

- `file_eager`：解码到应用缓存，仅保留最近一个；不会写入 Android 系统剪贴板，点击历史记录中的保存按钮后写入 `Download/`。
- `file_offer`：历史记录只保存文件名、大小和 relay ID，不会把文件内容长期存到手机；点击后才从服务端下载到 `Download/`。
- `25 MiB` 以上文件：在“大文件”页查看 deferred 登记并按需下载，上限由服务端配置，默认 `2 GiB`。
- 图片：应用内预览，点击保存后写入 `Download/`。

Android 分享发送端因为系统只提供 `content://` 文件源，`<=25 MiB` 文件继续使用 HTTP relay；这不会改变 PC 端接收的三档协议，也不会把大文件预先上传。

### 配置单文件上限（v2.6+）

只在**服务端启动时**配置，默认 `2 GiB`（2147483648 字节）。例如改为 20 GiB：

```bash
# Linux / macOS：启动参数，支持整数 KiB、MiB、GiB、TiB 或纯字节数
./clipcascade-server --file-relay-max-size 20GiB

# 或使用环境变量
CC_FILE_RELAY_MAX_BYTES=21474836480 ./clipcascade-server
```

Windows PowerShell：`$env:CC_FILE_RELAY_MAX_BYTES="21474836480"`，然后启动服务端程序；也可直接传 `--file-relay-max-size 20GiB`。

Docker Compose 在 `.env` 中写入 `CC_FILE_RELAY_MAX_BYTES=21474836480`，再运行 `docker compose up -d --force-recreate`。

启动参数优先于环境变量；环境变量也支持 `20GiB` 等整数单位。必须为正数，`0`、负数、无效值或超出平台范围的值会在启动时拒绝。修改后重启服务端生效；反向代理的请求体大小、超时以及可用磁盘空间也应允许目标文件大小。

**桌面端和 Android 需先升级到 v2.6，之后无需逐台配置或重新编译。** 每次 HTTP 上传或大文件登记会读取服务端当前上限，Web 首页也显示实际配置；旧客户端仍有 2 GiB 本地限制。v2.6 客户端连接没有配置接口的旧服务端时，按默认 2 GiB 处理。8 MiB 直传、25 MiB 自动中转的门槛保持不变；Android 仍会先保存一份大文件源，需要足够的本地空间。

接收端 `file_eager` 行为：

- 落盘到临时目录：
  - macOS/Linux: `${TMPDIR}/ClipCascade` 或 `/tmp/ClipCascade`
  - Windows: `%LOCALAPPDATA%\\Temp\\ClipCascade`
- 同时写入系统剪贴板文件路径，用户可直接粘贴。

临时文件清理：

- 接收文件时会自动清理 `24 小时`前的旧临时文件。
- Android 小文件缓存采用“只保留最近一个”策略；Android 发现扫描仅在主界面前台运行，网络变化时才重新扫描。

## 构建与环境

### 环境准备（必看）

基础环境：

- Go `1.22+`（建议与 CI 一致，当前 CI 使用 `1.25`）
- Git
- `PATH` 包含 `$(go env GOPATH)/bin`

按构建目标补充：

- Desktop/Linux 交叉编译：需要 Docker，并确保 Docker daemon 已启动。
- macOS Desktop 构建：需要 Xcode Command Line Tools（`xcode-select --install`）。
- Android 原生保活版（`mobile-android-native`）：
  - JDK `17`
  - Android SDK（`platform-tools`、`platforms;android-34`、`build-tools;34.0.0`）
  - Android NDK（通过 `brew install --cask android-ndk` 安装）
  - `gomobile`（`go install golang.org/x/mobile/cmd/gomobile@latest && gomobile init`）

建议设置的环境变量（已写入 `~/.zshrc`，新终端自动生效）：

```bash
export ANDROID_HOME="/opt/homebrew/share/android-commandlinetools"
export ANDROID_SDK_ROOT="$ANDROID_HOME"
export ANDROID_NDK_HOME="/opt/homebrew/Caskroom/android-ndk/<version>/AndroidNDK*.app/Contents/NDK"
```

说明：

- 项目已内置 `client-android-native-shell/android/gradlew`，不要求全局安装 Gradle。
- 若遇到 Gradle 缓存污染，可删除根目录 `.gradle-user-home/` 后重试。

### Linux 运行时依赖

**本节适用于 v2.5 及更新版本。v2.4 及更早版本使用旧剪贴板实现，请升级客户端；安装工具不会自动更新程序代码。**

#### 为什么系统已有剪贴板，还会提到剪贴板工具？

系统剪贴板负责复制和粘贴；KDE 的 Klipper 等历史管理器负责保存和展示历史；`wl-copy` / `wl-paste` / `xclip` 是供命令行程序访问系统剪贴板的工具。它们不会提供另一个独立的系统剪贴板。

本次实现已内置访问接口，**不再要求安装 `wl-clipboard`、`xclip` 或 `xsel`，也不要求更换、关闭原有历史管理器或切换到 X11 桌面。**

原生后端适用于 `client-desktop` 托盘端及 `client-desktop/cmd/desktop-ui` 窗口端。`client-mobile` 生成的 Fyne 演示桌面程序（`clipcascade-ui-desktop-linux-amd64`）仍使用 Fyne 剪贴板接口，未包含本次后端适配。

#### 不同桌面环境使用什么接口？

| 桌面 / 会话 | 本程序使用的接口 | 额外剪贴板工具 | 本次验证范围 |
| --- | --- | --- | --- |
| KDE Plasma / Wayland | 原生 Wayland data-control，事件监听 | 不需要 | Fedora 44 实机只读；独立 KWin 桌面完成文本、图片、文件往返测试 |
| GNOME 49+ / Wayland | 原生 Wayland data-control | 不需要 | 上游支持；尚未进行完整 GNOME 桌面实测 |
| GNOME 48 及更早 / Wayland | 使用会话已有的 XWayland 兼容接口 | 不需要 `wl-clipboard` / `xclip` | 无 data-control 且无 XWayland 时，无法进行后台读取，会报告接口不可用 |
| Sway / Hyprland 等 | 合成器提供的 ext / wlr data-control | 不需要 | 上游协议支持；尚未逐个桌面实测 |
| KDE / GNOME / XFCE / MATE / Cinnamon / DDE / UOS 的 X11 会话 | 内置 X11 协议后端 | 不需要 `xclip` / `xsel` | 独立 XWayland 显示上验证；各文件管理器仍需发行版实测 |
| 其他 Wayland 会话 | 优先探测 data-control，再尝试已有 X11 兼容接口 | 工具安装本身不能补齐合成器缺少的协议 | 按实际接口能力决定，不能仅凭桌面名称保证支持 |

桌面环境决定可用接口，发行版决定软件包名称。上游支持说明见 [clipboard v0.11.0 平台文档](https://github.com/golang-design/clipboard/blob/v0.11.0/README.md#platforms)。本程序不自动安装系统包或修改桌面会话。

#### 隐形式桌面托盘端（`clipcascade-desktop-linux-amd64`）

托盘界面仍需要 GTK3 和 Ayatana AppIndicator 运行库。已具备这些库的桌面无需重复安装；以下命令用于缺少运行库时补齐，**并不安装额外的剪贴板管理器**。

```bash
# Debian / Ubuntu / 统信 UOS / deepin：会通过依赖自动安装对应版本的 GTK3
sudo apt install libayatana-appindicator3-1

# Fedora
sudo dnf install gtk3 libayatana-appindicator-gtk3

# Arch Linux
sudo pacman -S gtk3 libayatana-appindicator
```

| 组件 | 用途 | 是否必需 |
| --- | --- | --- |
| GTK3 | 托盘程序的界面运行库 | 托盘产物需要，通常已安装 |
| Ayatana AppIndicator | 托盘图标和菜单 | 托盘产物需要 |
| `wl-clipboard` | 提供 `wl-copy` / `wl-paste`，便于人工诊断 Wayland 剪贴板 | 可选，本程序不调用 |
| `xclip` / `xsel` | 便于人工诊断 X11 剪贴板 | 可选，本程序不调用 |
| Klipper / 其他历史管理器 | 桌面已有的历史记录界面 | 继续使用原有组件，无需为同步再装一个 |

GNOME 如果没有显示托盘图标，可以启用 AppIndicator 扩展；这只解决托盘显示，不会给应用增加剪贴板读取权限。Fedora 对应包是 `gnome-shell-extension-appindicator`，启用方式见 [Fedora 包说明](https://packages.fedoraproject.org/pkgs/gnome-shell-extension-appindicator/gnome-shell-extension-appindicator/)。

托盘产物链接 `libayatana-appindicator3.so.1`，不要用只有 `libappindicator3.so.1` 的旧包替代。可用 `ldd ./build/clipcascade-desktop-linux-amd64` 检查是否确实缺少运行库。

#### 可选诊断工具：仅需要人工排查时安装

```bash
# Debian / Ubuntu：按当前会话选择需要的工具
sudo apt install wl-clipboard   # Wayland 诊断工具
sudo apt install xclip          # X11 诊断工具

# Fedora
sudo dnf install wl-clipboard   # Wayland 诊断工具
sudo dnf install xclip          # X11 诊断工具

# Arch Linux
sudo pacman -S wl-clipboard     # Wayland 诊断工具
sudo pacman -S xclip            # X11 诊断工具
```

`wl-paste --list-types` 可列出剪贴板格式；它是诊断手段，不是启动本程序的前置条件。复制正常、历史界面正常，但同步异常时，应检查程序后端、连接与发送日志，而不是据此认定系统缺少剪贴板。

#### 图形化桌面 UI（`clipcascade-desktop-ui-linux-amd64`）

以下是 Fyne 窗口和渲染所需的库，与剪贴板后端的选择独立。安装 `libX11` 运行库不等于切换到 X11 桌面。

```bash
sudo apt install libgl1 libx11-6 libxcursor1 libxrandr2 libxinerama1 libxi6 libxxf86vm1
```

Fyne 需要 OpenGL 2.0+。虚拟机和没有独显驱动的环境装 Mesa 软件渲染兜底：

```bash
sudo apt install libgl1-mesa-dri
```

该产物不需要 `libappindicator3` 和 webkit2gtk：Fyne 的 Linux 托盘走 `fyne.io/systray` 的纯 Go D-Bus 实现，Fyne v2.7 也不依赖 webkit。

#### glibc 版本要求

CI 的 `linux-amd64` 产物在 Debian 10 容器内编译，**只要求 glibc ≥ 2.28**，覆盖统信 UOS V20、deepin 20、Debian 10+、Ubuntu 18.10 及更新的发行版。

如果目标系统比这更老（例如基于 CentOS 7 的发行版，glibc 2.17），官方产物无法直接运行，需要在该系统内自行编译。`build-scripts/build_linux_legacy.sh` 记录了所需的系统依赖与编译参数，可参照改成对应发行版的包管理命令；其中的 GLIBC 守卫（用 `objdump -T` 校验产物符号版本上限）建议保留。

### 常用构建命令

```bash
./build-scripts/build.sh server
./build-scripts/build.sh server-cross
./build-scripts/build.sh desktop
./build-scripts/build.sh cross
./build-scripts/build.sh desktop-ui
./build-scripts/build.sh desktop-ui-cross
./build-scripts/build.sh mobile-android-native
```

`mobile-android-native` 产物：

- `build/ClipCascade-Android-Installable.apk`（可直接安装）

### Windows 黑框模式

- 默认：Windows 桌面端保留控制台黑框（便于看日志）。
- 无黑框托盘模式：

```bash
CLIPCASCADE_WINDOWS_GUI=1 ./build-scripts/build.sh cross
```

## 环境变量

### Server 运行时

相对路径默认按服务端二进制所在目录解析，推荐发布包结构为 `clipcascade-server` 同级放 `database/`、`uploads/`、`plugins/`。

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `CC_PORT` | `5008` | 服务端监听端口 |
| `CC_MAX_MESSAGE_SIZE_IN_MiB` | `20` | WebSocket 单消息大小上限，单位 MiB |
| `CC_MAX_MESSAGE_SIZE_IN_BYTES` | `0` | WebSocket 单消息大小上限，单位字节；大于 0 时优先生效 |
| `CC_P2P_ENABLED` | `false` | 是否启用 P2P 信令与 P2P 同步模式 |
| `CC_P2P_STUN_URL` | `stun:stun.l.google.com:19302` | WebRTC STUN 地址 |
| `CC_ALLOWED_ORIGINS` | 空（仅同源） | 跨域浏览器访问时显式配置来源，多个来源用逗号分隔 |
| `CC_SIGNUP_ENABLED` | `false` | 是否开放自助注册 |
| `CC_MAX_USER_ACCOUNTS` | `-1` | 最大用户数量；`-1` 表示不限制 |
| `CC_SESSION_TIMEOUT` | `10080` | 登录会话有效期，单位分钟（默认 7 天） |
| `CC_API_RATE_LIMIT` | `240` | 每 IP 每分钟 `/api/*` 请求上限；`0` 表示关闭 |
| `CC_MAX_ATTEMPTS_PER_IP` | `30` | 暴力破解防护：单 IP 尝试阈值 |
| `CC_LOCK_TIMEOUT_SECONDS` | `60` | 触发锁定后的初始锁定时间 |
| `CC_LOCK_TIMEOUT_SCALING_FACTOR` | `2` | 连续触发锁定后的时间放大倍数 |
| `CC_BFA_CACHE_ENABLED` | `true` | 是否启用暴力破解防护缓存 |
| `CC_DATABASE_PATH` | `./database/clipcascade.db` | SQLite 数据库路径 |
| `CC_FILE_RELAY_ENABLED` | `true` | 是否启用 HTTP 文件中转 |
| `CC_FILE_RELAY_DIR` | `./uploads` | HTTP 文件中转存储目录 |
| `CC_FILE_RELAY_MAX_BYTES` | `2147483648` | HTTP 文件中转单文件上限，默认 2 GiB；支持字节数或 `20GiB` 等整数单位；启动参数优先 |
| `CC_FILE_RELAY_TTL_SECONDS` | `86400` | HTTP 文件中转文件保留时间 |
| `CC_EXTERNAL_BROKER_ENABLED` | `false` | 是否启用外部 STOMP broker |
| `CC_BROKER_HOST` | `localhost` | 外部 broker 主机 |
| `CC_BROKER_PORT` | `61613` | 外部 broker 端口 |
| `CC_AUTOMATION_ENABLED` | `false` | 是否启用服务端自动化引擎 |
| `CC_AUTOMATION_MODE` | `observe` | 自动化模式：`observe` 只观察，`enforce` 执行阻断 |
| `CC_AUTOMATION_RULES_PATH` | 空 | 自动化规则 JSONC 文件路径 |
| `CC_AUTOMATION_COMMANDS_PATH` | 空 | 本地命令白名单 JSONC 文件路径 |
| `CC_AUTOMATION_PLUGINS_DIR` | `./plugins` | 插件目录；相对路径按服务端二进制所在目录解析 |
| `CC_PLUGIN_SHA256` | 空 | 可选的 WASI 插件 SHA-256 白名单，多个值用逗号分隔 |
| `CC_AUTOMATION_COMMAND_TIMEOUT_SECONDS` | `30` | 本地命令单次执行超时 |
| `CC_AUTOMATION_COMMAND_MAX_OUTPUT_BYTES` | `65536` | 本地命令 stdout 最大读取字节数 |
| `CC_AUTOMATION_PLUGIN_TIMEOUT_SECONDS` | `30` | WASI 插件单次执行超时 |
| `CC_AUTOMATION_PLUGIN_MAX_OUTPUT_BYTES` | `65536` | WASI 插件 stdout 最大读取字节数 |
| `CC_AUTOMATION_TRUSTED_COPY_ENABLED` | `false` | 是否启用 `/api/automation/copy` 可信复制入口 |
| `CC_AUTOMATION_COPY_MAX_BYTES` | `262144` | 可信复制入口请求体大小上限 |

### Web 剪贴板运行时

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `WEBCLIP_PORT` | `5009` | Web 剪贴板端口，占用时自动加 1 |
| `WEBCLIP_DB_PATH` | 二进制目录 `data.db` | Web 剪贴板数据库路径 |
| `WEBCLIP_UPLOAD_DIR` | 二进制目录 `uploads/` | Web 剪贴板上传目录 |
| `WEBCLIP_PASSWORD` | 空 | 设置后全站启用访问口令 |

### 桌面端运行时

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `CLIPCASCADE_PASSWORD` | 空 | 桌面端密码覆盖；设置后不从本地配置读取密码 |
| `XDG_CONFIG_HOME` | 系统默认 | Linux 配置目录标准变量 |
| `APPDATA` | 系统默认 | Windows 配置目录标准变量 |
| `WAYLAND_DISPLAY` | 系统默认 | Linux 下用于判断是否优先使用 Wayland 剪贴板工具 |

### 构建脚本

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `VERSION` | `git describe --tags --always` 或 `dev` | 注入二进制版本号 |
| `CLIPCASCADE_WINDOWS_GUI` | `0` | `1` 表示构建 Windows 桌面端时隐藏控制台窗口 |
| `ANDROID_HOME` | 自动探测 Homebrew Android SDK | Android SDK 路径；Android 原生端构建会读取 |
| `ANDROID_SDK_ROOT` | 跟随 `ANDROID_HOME` | Android SDK 标准路径变量；未设置时脚本会用 `ANDROID_HOME` 填充 |
| `ANDROID_NDK_HOME` | 自动探测 | Android 原生端构建使用的 NDK 路径 |
| `CC_ANDROID_API` | `26` | Android 原生端构建 API level |
| `GRADLE_USER_HOME` | 根目录 `.gradle-user-home/` | Android Gradle 缓存目录；默认使用项目内目录避免污染全局缓存 |
| `JAVA_HOME` | 系统默认 | Gradle Wrapper 使用的 JDK 路径；建议 JDK 17 |
| `SDKROOT` | Xcode SDK 自动探测 | macOS CGO 构建 SDK；无效时脚本会清理 |
| `PATH` | 系统默认 | 需要包含 `go`、`gomobile`、`fyne`、`fyne-cross`、`docker` 等构建工具 |

## 常见问题

### 1) Docker 相关构建失败

报错：`Cannot connect to the Docker daemon ...`

处理：

```bash
open -a Docker
# 或
open -a OrbStack
```

确认 `docker info` 正常后重试。

### 2) 登录页点 Create 显示 Signup is disabled

这是配置行为（默认关闭注册）。

- 开启公开注册：`CC_SIGNUP_ENABLED=true`
- 推荐方式：保持关闭，由管理员在 `/advance` 新增用户。

### 3) 文件能收到提示但粘贴不可用

请确认两端都使用最新 desktop 二进制，并检查日志是否出现：

- `应用：准备发送剪贴板更新 类型=file_eager`
- `剪贴板：已接收并写入文件到临时目录`
- Windows 端还应出现 `剪贴板：Windows 已写入文件剪贴板`。如果没有，说明接收端没有成功写入 `CF_HDROP`，请更新 Windows desktop 二进制。

### 4) Android 分享图片到 Windows 后不能粘贴

请确认 Windows desktop 已更新到包含图片规范化写入的版本。Android 分享图片仍按 `image` 同步，Windows 端应写入图片剪贴板格式，而不是把图片保存为文件路径。


### 5) Linux 上启动报 `GLIBC_2.xx not found`

```
./clipcascade-desktop-linux-amd64: /lib/x86_64-linux-gnu/libc.so.6:
version `GLIBC_2.34' not found (required by ./clipcascade-desktop-linux-amd64)
```

这是二进制要求的 glibc 版本高于系统提供的版本。v2.2 之前的产物在 Ubuntu 24.04 上编译，要求 `GLIBC_2.32` / `GLIBC_2.34`，在统信 UOS V20、deepin 20（glibc 2.28）这类 Debian 10 系系统上无法启动。

升级到 v2.2 及之后的产物即可：Linux 产物改为在 Debian 10 容器内编译，只要求 glibc ≥ 2.28。可以这样确认：

```bash
objdump -T clipcascade-desktop-linux-amd64 | grep -oE 'GLIBC_2\.[0-9]+' | sort -uV
```

输出里不应出现高于 `GLIBC_2.28` 的版本。

同时请确认已装齐 [Linux 运行时依赖](#linux-运行时依赖)，尤其是 `libgtk-3-0` 和 `libayatana-appindicator3-1` —— 缺少这两个库同样会在启动阶段直接失败。

## 社区

[LINUX DO](https://linux.do/)

## 开源协议

本项目基于 [Apache License 2.0](LICENSE) 协议开源。
