#!/usr/bin/env bash
set -euo pipefail

# ============================================================
# ClipCascade Go - 构建脚本 (简化版 - 原生优先)
# 用法: ./scripts/build.sh [target...]
# ============================================================

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
BUILD_DIR="$ROOT_DIR/build"
VERSION="${VERSION:-$(git describe --tags --always 2>/dev/null || echo "dev")}"
LDFLAGS="-s -w -X main.Version=$VERSION"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

info()  { echo -e "${GREEN}[信息]${NC}  $*"; }
warn()  { echo -e "${YELLOW}[警告]${NC}  $*"; }
error() { echo -e "${RED}[错误]${NC} $*" >&2; }

mkdir -p "$BUILD_DIR"

# 清理可能导致 CGO/Xcode 误指向不存在 SDK 的环境变量
sanitize_macos_env() {
    if [[ "$(uname)" != "Darwin" ]]; then
        return 0
    fi
    if [[ -n "${SDKROOT:-}" && ! -d "${SDKROOT}" ]]; then
        warn "检测到无效 SDKROOT=${SDKROOT}，已自动清除后重试。"
        unset SDKROOT
    fi
}

can_build_macos_cgo() {
    [[ "$(uname)" == "Darwin" ]] || return 1
    command -v clang >/dev/null 2>&1 || return 1
    local sdk_path
    sdk_path="$(xcrun --show-sdk-path 2>/dev/null || true)"
    [[ -n "$sdk_path" && -d "$sdk_path" ]]
}

# ─── 检查环境 ───
check_go() {
    if ! command -v go &>/dev/null; then
        error "未找到 Go 环境。"
        exit 1
    fi
    local cur_proxy
    cur_proxy="$(go env GOPROXY 2>/dev/null || true)"
    if [[ "$cur_proxy" == *"mirrors.aliyun.com/goproxy"* ]]; then
        warn "检测到 GOPROXY 指向异常镜像 mirrors.aliyun.com，已自动切换为 goproxy.cn + proxy.golang.org"
        export GOPROXY="https://goproxy.cn,https://proxy.golang.org,direct"
    fi
}

check_docker() {
    if ! command -v docker &>/dev/null; then
        error "未找到 Docker 环境。"
        exit 1
    fi
}

docker_daemon_ready() {
    command -v docker &>/dev/null || return 1
    docker info >/dev/null 2>&1
}

check_gomobile() {
    if ! command -v gomobile &>/dev/null; then
        local gopath_bin="$(go env GOPATH)/bin/gomobile"
        if [ -x "$gopath_bin" ]; then
            export PATH="$(go env GOPATH)/bin:$PATH"
        else
            warn "未找到 gomobile，正在尝试安装..."
            go install golang.org/x/mobile/cmd/gomobile@latest || { error "gomobile 安装失败。"; exit 1; }
            export PATH="$(go env GOPATH)/bin:$PATH"
            gomobile init || { error "gomobile init 失败。"; exit 1; }
        fi
    fi
}

# ─── 构建函数 ───
build_server() {
    info "正在构建服务端 (本地平台)..."
    cd "$ROOT_DIR/server"
    go build -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-server" .
    info "✅ 服务端构建成功 → $BUILD_DIR/clipcascade-server"
}

build_server_cross() {
    info "正在为所有平台交叉编译服务端 (纯 Go)..."
    cd "$ROOT_DIR/server"
    local platforms=("linux/amd64" "linux/arm64" "darwin/amd64" "darwin/arm64" "windows/amd64")
    local failed=0

    for p in "${platforms[@]}"; do
        local os="${p%/*}" arch="${p#*/}"
        local ext=""
        [[ "$os" == "windows" ]] && ext=".exe"
        info "  → 编译中: $os/$arch"
        CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-server-${os}-${arch}${ext}" . || { warn "    ⚠ $os/$arch 服务端构建失败"; failed=1; }
    done
    if [[ "$failed" == 0 ]]; then info "✅ 服务端交叉编译完成"; fi
    return "$failed"
}

build_web_clip() {
    info "正在构建 Web 剪贴板 (本地平台)..."
    cd "$ROOT_DIR/server-web-clip"
    CGO_ENABLED=0 go build -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-web" .
    info "✅ Web 剪贴板构建成功 → $BUILD_DIR/clipcascade-web"
}

build_web_clip_cross() {
    info "正在为所有平台交叉编译 Web 剪贴板 (纯 Go)..."
    cd "$ROOT_DIR/server-web-clip"
    local platforms=("linux/amd64" "linux/arm64" "darwin/amd64" "darwin/arm64" "windows/amd64")
    local failed=0
    for p in "${platforms[@]}"; do
        local os="${p%/*}" arch="${p#*/}"
        local ext=""
        [[ "$os" == "windows" ]] && ext=".exe"
        info "  → 编译中: $os/$arch"
        CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-web-${os}-${arch}${ext}" . || { warn "    ⚠ $os/$arch Web 构建失败"; failed=1; }
    done
    if [[ "$failed" == 0 ]]; then info "✅ Web 剪贴板交叉编译完成"; fi
    return "$failed"
}

build_plugins() {
    info "正在构建官方 WASI 插件..."
    local plugins_build_dir="$BUILD_DIR/plugins"
    mkdir -p "$plugins_build_dir"

    local official_dir="$ROOT_DIR/plugins/official"
    if [[ ! -d "$official_dir" ]]; then
        warn "    ⚠ 未找到官方插件目录: $official_dir"
        return 0
    fi

    local built=0 failed=0
    local src_dir plugin_id out_dir
    for src_dir in "$official_dir"/*; do
        [[ -d "$src_dir" ]] || continue
        plugin_id="$(basename "$src_dir")"
        if [[ ! -d "$src_dir/cmd/$plugin_id" ]]; then
            warn "    ⚠ 跳过插件 $plugin_id：缺少 cmd/$plugin_id"
            continue
        fi
        if [[ ! -f "$src_dir/clipcascade.plugin.jsonc" || ! -f "$src_dir/README.md" ]]; then
            warn "    ⚠ 跳过插件 $plugin_id：缺少 clipcascade.plugin.jsonc 或 README.md"
            continue
        fi

        out_dir="$plugins_build_dir/$plugin_id"
        mkdir -p "$out_dir"
        cp "$src_dir/clipcascade.plugin.jsonc" "$out_dir/"
        cp "$src_dir/README.md" "$out_dir/"

        info "  → 编译中: $plugin_id (wasip1/wasm)"
        cd "$src_dir"
        if GOWORK=off GOOS=wasip1 GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$out_dir/$plugin_id.wasm" ./cmd/$plugin_id; then
            built=$((built + 1))
        else
            warn "    ⚠ 插件 $plugin_id 构建失败"
            failed=1
        fi
    done
    info "✅ 官方插件构建完成，共 $built 个 → $plugins_build_dir"
    cd "$ROOT_DIR"
    return "$failed"
}

build_desktop() {
    info "正在构建桌面客户端 (本地平台)..."
    cd "$ROOT_DIR/client-desktop"
    # 本地编译使用默认 CGO 设置
    go build -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-desktop" .
    info "✅ 桌面端构建成功 → $BUILD_DIR/clipcascade-desktop"
}

build_desktop_cross() {
    local host_os=$(go env GOOS)
    local failed=0
    local docker_network_args=()
    if [[ -n "${CLIPCASCADE_DOCKER_ADD_HOST:-}" ]]; then
        docker_network_args=(--add-host "$CLIPCASCADE_DOCKER_ADD_HOST")
    fi
    info "正在为所有平台交叉编译桌面端..."
    sanitize_macos_env
    
    cd "$ROOT_DIR/client-desktop"
    mkdir -p "$BUILD_DIR"
    
    # 1. macOS (Darwin) - 原生编译（原子替换，避免正在运行的 arm64 进程签名失效）
    if [[ "$host_os" == "darwin" ]] && can_build_macos_cgo; then
        local sdk_path
        sdk_path="$(xcrun --show-sdk-path)"
        info "  → 编译中: darwin/amd64"
        if env SDKROOT="$sdk_path" GOOS=darwin GOARCH=amd64 CGO_ENABLED=1 go build -ldflags="$LDFLAGS" -o "$BUILD_DIR/.tmp-clipcascade-desktop-darwin-amd64" .; then
            mv -f "$BUILD_DIR/.tmp-clipcascade-desktop-darwin-amd64" "$BUILD_DIR/clipcascade-desktop-darwin-amd64"
        else
            rm -f "$BUILD_DIR/.tmp-clipcascade-desktop-darwin-amd64"
            warn "    ⚠ darwin/amd64 编译失败"; failed=1
        fi
        info "  → 编译中: darwin/arm64"
        if env SDKROOT="$sdk_path" GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 go build -ldflags="$LDFLAGS" -o "$BUILD_DIR/.tmp-clipcascade-desktop-darwin-arm64" .; then
            mv -f "$BUILD_DIR/.tmp-clipcascade-desktop-darwin-arm64" "$BUILD_DIR/clipcascade-desktop-darwin-arm64"
        else
            rm -f "$BUILD_DIR/.tmp-clipcascade-desktop-darwin-arm64"
            warn "    ⚠ darwin/arm64 编译失败"; failed=1
        fi
    else
        warn "    ⚠ 跳过 macOS 构建 (缺少可用 Xcode/SDK/clang)"
        failed=1
    fi
    
    # 2. Windows - 默认使用 -H=windowsgui（无黑框、托盘模式）
    # 如需保留控制台窗口看日志调试，请设置: CLIPCASCADE_WINDOWS_GUI=0
    info "  → 编译中: windows/amd64 (100% Pure Go)"
    local win_ldflags="$LDFLAGS"
    if [[ "${CLIPCASCADE_WINDOWS_GUI:-1}" == "1" ]]; then
        win_ldflags="$LDFLAGS -H=windowsgui"
    fi
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="$win_ldflags" -o "$BUILD_DIR/clipcascade-desktop-windows-amd64.exe" . || { warn "    ⚠ windows/amd64 编译失败"; failed=1; }
    # 3. Linux - 在 Debian 10 容器内编译（glibc 2.28）
    #    统信 UOS V20 / deepin 20 等基于 Debian 10，用新 glibc 编出来的产物会直接
    #    报 "version `GLIBC_2.34' not found"。产物只要求 glibc >= 2.28，同时兼容
    #    所有更新的发行版，产物文件名和路径保持不变。
    info "  → 编译中: linux/amd64 (通过 Docker / Debian 10)"
    if docker_daemon_ready; then
        docker run --rm --platform linux/amd64 "${docker_network_args[@]}" -v "$ROOT_DIR:/src" -e VERSION="$VERSION" -e DEBIAN_ARCHIVE_URL -e DEBIAN_SECURITY_ARCHIVE_URL -e OUT="/src/build/clipcascade-desktop-linux-amd64" "${CLIPCASCADE_LINUX_BUILD_IMAGE:-debian:buster}" bash /src/build-scripts/build_linux_legacy.sh desktop || { warn "    ⚠ linux/amd64 编译失败"; failed=1; }
    else
        warn "    ⚠ Docker daemon 不可用，跳过 Linux 交叉编译（如需强制校验请设置 CLIPCASCADE_REQUIRE_DOCKER=1）"
        if [[ "${CLIPCASCADE_REQUIRE_DOCKER:-0}" == "1" ]]; then
            failed=1
        fi
    fi

    if [[ "$failed" == 0 ]]; then info "✅ 桌面端交叉编译完成"; fi
    return "$failed"
}

export PATH="$PATH:$(go env GOPATH)/bin"

check_fyne() {
    if ! command -v fyne &> /dev/null; then
        warn "未找到 fyne 命令，正在尝试安装..."
        go install fyne.io/tools/cmd/fyne@latest
        if ! command -v fyne &> /dev/null; then
            error "安装 fyne 失败。请确保 $(go env GOPATH)/bin 在您的 PATH 中。"
            exit 1
        fi
        info "✅ fyne 安装成功。"
    fi
}

build_desktop_ui() {
    info "正在构建桌面端 UI 版 (完整桌面同步能力 + Fyne 窗口)..."
    sanitize_macos_env
    mkdir -p "$BUILD_DIR"
    local os=$(go env GOOS)
    local arch=$(go env GOARCH)
    
    cd "$ROOT_DIR/client-desktop"
    if ! go build -tags desktopui -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-desktop-ui-$os-$arch" ./cmd/desktop-ui; then
        warn "⚠ 桌面 UI 构建失败，已跳过（可稍后单独执行 ./scripts/build.sh desktop-ui）"
        cd "$ROOT_DIR"
        return 1
    fi
    info "✅ 桌面 UI 构建成功 → $BUILD_DIR/clipcascade-desktop-ui-$os-$arch"
    cd "$ROOT_DIR"
}

check_fyne_cross() {
    if ! command -v fyne-cross &> /dev/null; then
        warn "未找到 fyne-cross 命令，正在尝试安装..."
        go install github.com/fyne-io/fyne-cross@latest
        if ! command -v fyne-cross &> /dev/null; then
            error "安装 fyne-cross 失败。请确保 $(go env GOPATH)/bin 在您的 PATH 中。"
            exit 1
        fi
        info "✅ fyne-cross 安装成功。"
    fi
}

build_desktop_ui_cross() {
    info "正在为所有平台交叉编译桌面端 UI 版..."
    sanitize_macos_env
    mkdir -p "$BUILD_DIR"

    local host_os=$(go env GOOS)
    local failed=0
    local docker_network_args=()
    if [[ -n "${CLIPCASCADE_DOCKER_ADD_HOST:-}" ]]; then
        docker_network_args=(--add-host "$CLIPCASCADE_DOCKER_ADD_HOST")
    fi
    if [[ "$host_os" == "darwin" ]] && can_build_macos_cgo; then
        local sdk_path
        sdk_path="$(xcrun --show-sdk-path)"
        cd "$ROOT_DIR/client-desktop"

        info "    → 编译中: darwin/amd64 (UI 版，本机 CGO)"
        env SDKROOT="$sdk_path" GOOS=darwin GOARCH=amd64 CGO_ENABLED=1 go build -tags desktopui -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-desktop-ui-darwin-amd64" ./cmd/desktop-ui || { warn "⚠ macOS Intel UI 构建失败"; failed=1; }

        info "    → 编译中: darwin/arm64 (UI 版，本机 CGO)"
        env SDKROOT="$sdk_path" GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 go build -tags desktopui -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-desktop-ui-darwin-arm64" ./cmd/desktop-ui || { warn "⚠ macOS Apple Silicon UI 构建失败"; failed=1; }
    else
        warn "⚠ 跳过 macOS UI 跨架构构建 (缺少可用 Xcode/SDK/clang 或非 macOS 主机)"
        failed=1
    fi

    cd "$ROOT_DIR/client-desktop"
    info "    → 编译中: windows/amd64 (UI 版)"
    if [[ "$host_os" == "windows" ]]; then
        GOOS=windows GOARCH=amd64 CGO_ENABLED=1 go build -tags desktopui -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-desktop-ui-windows-amd64.exe" ./cmd/desktop-ui || { warn "⚠ Windows UI 构建失败"; failed=1; }
    elif command -v x86_64-w64-mingw32-gcc &> /dev/null; then
        CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++ GOOS=windows GOARCH=amd64 CGO_ENABLED=1 go build -tags desktopui -ldflags="$LDFLAGS" -o "$BUILD_DIR/clipcascade-desktop-ui-windows-amd64.exe" ./cmd/desktop-ui || { warn "⚠ Windows UI 构建失败"; failed=1; }
    elif docker_daemon_ready && command -v fyne-cross &> /dev/null; then
        if fyne-cross windows -arch=amd64 -app-id com.clipcascade.desktopui -tags desktopui ./cmd/desktop-ui; then
            mv fyne-cross/bin/windows-amd64/desktop-ui.exe "$BUILD_DIR/clipcascade-desktop-ui-windows-amd64.exe" || failed=1
        else
            warn "⚠ Windows UI 构建失败"
            failed=1
        fi
    else
        warn "⚠ 跳过 Windows UI 构建：需要 MinGW 或 Docker 和 fyne-cross"
        failed=1
    fi

    info "    → 编译中: linux/amd64 (UI 版, 通过 Docker / Debian 10)"
    if docker_daemon_ready; then
        docker run --rm --platform linux/amd64 "${docker_network_args[@]}" -v "$ROOT_DIR:/src" -e VERSION="$VERSION" -e DEBIAN_ARCHIVE_URL -e DEBIAN_SECURITY_ARCHIVE_URL -e OUT="/src/build/clipcascade-desktop-ui-linux-amd64" "${CLIPCASCADE_LINUX_BUILD_IMAGE:-debian:buster}" bash /src/build-scripts/build_linux_legacy.sh desktop-ui || { warn "⚠ Linux UI 构建失败"; failed=1; }
    else
        warn "⚠ 跳过 Linux UI 构建：Docker daemon 不可用"
        failed=1
    fi

    if [[ "$failed" == 0 ]]; then info "✅ 桌面 UI 交叉编译完成"; fi
    cd "$ROOT_DIR"
    return "$failed"
}


build_mobile_android_native() {
    info "正在构建 Android 原生保活版 (.apk, 前台服务 + 无障碍)..."
    cd "$ROOT_DIR"
    if ! bash "$ROOT_DIR/build-scripts/build_android.sh"; then
        warn "⚠ Android 原生保活版构建失败，请检查 gomobile/Gradle/Android SDK 环境"
        return 1
    fi
    info "✅ Android 原生保活版构建流程完成"
}

build_mobile_ios() {
    info "正在构建 iOS 端 (.app)..."
    if [[ "$(uname)" != "Darwin" ]]; then
        error "iOS 构建必须在 macOS 上执行。"
        exit 1
    fi
    check_fyne
    mkdir -p "$BUILD_DIR"
    cd "$ROOT_DIR/client-mobile"
    fyne package -os ios -app-id com.clipcascade.mobile -release || warn "⚠ iOS 构建失败: 缺少 Apple 开发者证书 (如需免签，请参阅 README 手动通过 Xcode 编译)"
    mv ClipCascade.app "$BUILD_DIR/clipcascade-mobile.app" 2>/dev/null || true
    if [ -d "$BUILD_DIR/clipcascade-mobile.app" ]; then
        info "✅ iOS 构建成功 → $BUILD_DIR/clipcascade-mobile.app"
    fi
    cd "$ROOT_DIR"
}

build_docker() {
    info "正在构建 Docker 镜像..."
    check_docker
    cd "$ROOT_DIR"
    docker build -t clipcascade -f server/Dockerfile . || { error "Docker 镜像构建失败"; exit 1; }
    info "✅ Docker 镜像构建成功 → clipcascade:latest"
}

tidy() {
    info "清理模块依赖..."
    for d in core server client-desktop server-web-clip; do
        if [ -d "$ROOT_DIR/$d" ]; then
            cd "$ROOT_DIR/$d" && go mod tidy
        fi
    done
    info "✅ 整理完成"
}

clean() {
    info "移除构建产物..."
    rm -rf "$BUILD_DIR"
}

show_help() {
    echo "ClipCascade 全能构建脚本 (无 CGO 依赖重制版 & Fyne UI 合并版)"
    echo "用法: $0 {server|server-cross|plugins|desktop|desktop-ui|desktop-ui-cross|cross|mobile-android-native|docker|all|tidy|clean}"
    echo
    echo "命令:"
    echo "  desktop          构建当前系统原生隐形式 Desktop 托盘端 (无界面纯后台)"
    echo "  desktop-ui       构建当前系统的 Fyne 图形化 Desktop 桌面端面板 (可视化操作)"
    echo "  desktop-ui-cross 跨平台编译图形化桌面端面板 (macOS 本机编译；Windows 使用 MinGW 或 Docker；Linux 依赖 Docker)"
    echo "  cross            交叉编译 Mac、Windows、Linux 命令行托盘端及 Server、Web"
    echo "  mobile-android-native 使用 gomobile + Kotlin 构建 Android 原生保活版 (.apk)"
    echo "  server           构建本地 Server 二进制文件"
    echo "  server-cross     交叉编译所有平台 Server 架构"
    echo "  plugins          构建官方 WASI 插件到 build/plugins"
    echo "  docker           将 Server 构建为 Docker 镜像"
    echo "  all              构建命令行托盘端、Server、Web 剪贴板和官方插件；图形版和移动端需单独构建"
    echo "  tidy             对所有模块运行 'go mod tidy'"
    echo "  clean            删除生成的 build 目录和所有二进制文件"
}

# ─── 主流程 ───
if [[ -d "/opt/homebrew/share/android-ndk" && -z "${ANDROID_NDK_HOME:-}" ]]; then
    export ANDROID_NDK_HOME="/opt/homebrew/share/android-ndk"
fi

if [[ -d "/usr/local/share/android-ndk" && -z "${ANDROID_NDK_HOME:-}" ]]; then
    export ANDROID_NDK_HOME="/usr/local/share/android-ndk"
fi

check_go
[[ $# -eq 0 ]] && show_help && exit 0

for target in "$@"; do
    case "$target" in
        server)           build_server ;;
        server-cross)     build_server_cross ;;
        plugins)          build_plugins ;;
        desktop)          build_desktop ;;
        desktop-ui)       build_desktop_ui ;;
        desktop-ui-cross) build_desktop_ui_cross ;;
        web-clip)         build_web_clip ;;
        web-clip-cross)   build_web_clip_cross ;;
        cross)            failed=0
                          build_server_cross || failed=1
                          build_desktop_cross || failed=1
                          build_web_clip_cross || failed=1
                          [[ "$failed" == 0 ]] || exit 1 ;;
        mobile-android-native) build_mobile_android_native ;;
        docker)           build_docker ;;
        all)              failed=0
                          build_server_cross || { warn "server-cross 构建失败"; failed=1; }
                          build_plugins || { warn "plugins 构建失败"; failed=1; }
                          build_desktop_cross || { warn "desktop-cross 构建失败"; failed=1; }
                          build_web_clip_cross || { warn "web-clip-cross 构建失败"; failed=1; }
                          [[ "$failed" == 0 ]] || exit 1 ;;
        tidy)           tidy ;;
        clean)          clean ;;
        *)              show_help; exit 1 ;;
    esac
done

info "操作完成!"
