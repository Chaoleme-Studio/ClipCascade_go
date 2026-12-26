// Package clipboard 提供跨平台的剪贴板监控和管理功能。
package clipboard

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.design/x/clipboard"
	_ "golang.org/x/image/webp"

	"github.com/clipcascade/pkg/constants"
	pkgcrypto "github.com/clipcascade/pkg/crypto"
	"github.com/clipcascade/pkg/sizefmt"
)

// Manager 处理剪贴板监听、更改检测和内容编码。
type Manager struct {
	clipboardMu        sync.Mutex // 原生读取与远端写入串行，防止旧快照覆盖粘贴回环守卫
	mu                 sync.Mutex
	lastHash           uint64
	ignoreChangeCounts map[int64]struct{}
	onCopy             func(payload string, payloadType string, filename string)
	notifier           func(title, message string)
}

// fileStubPayload 是文件懒加载模式下的轻量元信息，不包含文件内容。
type fileStubPayload struct {
	Count      int      `json:"count"`
	TotalBytes int64    `json:"total_bytes"`
	Names      []string `json:"names,omitempty"`
	Lazy       bool     `json:"lazy"`
}

const tempFileRetention = 24 * time.Hour

// NewManager 创建一个新的剪贴板 Manager。
func NewManager() *Manager {
	return &Manager{}
}

// Init 初始化剪贴板子系统。在某些平台上必须从 main goroutine 调用。
func (m *Manager) Init() error {
	return initClipboardBackend()
}

// CleanupExpiredTempFiles 在启动阶段清理超过保留时长的临时文件。
func (m *Manager) CleanupExpiredTempFiles() {
	tempDir := filepath.Join(os.TempDir(), "ClipCascade")
	cleanupOldTempFiles(tempDir, tempFileRetention)
}

// OnCopy 设置剪贴板内容更改时的回调。
func (m *Manager) OnCopy(fn func(payload string, payloadType string, filename string)) {
	m.onCopy = fn
}

// SetNotifier 设置可选通知回调，避免 clipboard 包直接依赖 UI 层。
func (m *Manager) SetNotifier(fn func(title, message string)) {
	m.notifier = fn
}

// Watch 开始监控剪贴板变更。
// 它通过轮询系统底层的变更计数器（SequenceNumber/ChangeCount）来实现零 CGO 的事件驱动模拟。
func (m *Manager) Watch(ctx context.Context) {
	go m.watchClipboardBackend(ctx)
}

func (m *Manager) watchLegacyByChangeCount(ctx context.Context) {
	var lastCount int64 = -1

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			count := getPlatformChangeCount()
			if count == lastCount {
				continue
			}

			// 只有在初始启动后的第一次变化才处理，或者计数器确实发生了位移
			if lastCount != -1 && !m.consumeIgnoredChangeCount(count) {
				m.handleSystemChange()
			}
			lastCount = count
		}
	}
}

// handleSystemChange 当检测到系统剪贴板变动时，按严格的物理优先级尝试读取。
func (m *Manager) handleSystemChange() {
	if m.handleFileChange() {
		return
	}

	if runtime.GOOS == "darwin" {
		if data, _ := getPlatformImage(); len(data) > 0 {
			if m.handleChange(base64.StdEncoding.EncodeToString(data), constants.TypeImage, "") {
				return
			}
		}

		if data, _ := getPlatformText(); len(data) > 0 {
			if m.handleChange(string(data), constants.TypeText, "") {
				return
			}
		}
		return
	}

	if runtime.GOOS == "windows" {
		if data, _ := getPlatformImage(); len(data) > 0 {
			if m.handleChange(base64.StdEncoding.EncodeToString(data), constants.TypeImage, "") {
				return
			}
		}

		if data, _ := getPlatformText(); len(data) > 0 {
			if m.handleChange(string(data), constants.TypeText, "") {
				return
			}
		}
	}

	// 优先级 2: 图像
	if data, _ := clipboard.Read(context.Background(), clipboard.FmtImage); len(data) > 0 {
		if m.handleChange(base64.StdEncoding.EncodeToString(data), constants.TypeImage, "") {
			return
		}
	}

	// 优先级 3: 文本 (兜底)
	if data, _ := clipboard.Read(context.Background(), clipboard.FmtText); len(data) > 0 {
		if m.handleChange(string(data), constants.TypeText, "") {
			return
		}
	}
}

func (m *Manager) handleFileChange() bool {
	// 优先级 1: 文件 (CF_HDROP / Mac Class furl / Linux uri-list)
	paths, _ := getPlatformFilePaths()
	return m.handleFilePaths(paths)
}

func (m *Manager) handleFilePaths(paths []string) bool {
	if len(paths) > 0 {
		// 单文件且大小可控时，使用 eager 直传保证跨端可粘贴。
		if len(paths) == 1 {
			if payload, name, ok := fileClipboardPayload(paths); ok {
				return m.handleChange(payload, constants.TypeFileEager, name)
			}
		}
		// 其余情况走懒加载占位符（多文件/超大文件）。
		payload, meta, _ := fileClipboardPayload(paths)
		if payload == "" {
			return false
		}
		if meta == "" {
			meta = buildFileStubMeta(paths)
		}
		return m.handleChange(payload, constants.TypeFileStub, meta)
	}
	return false
}

// handleChange 处理剪贴板更改事件。
func (m *Manager) handleChange(payload string, payloadType string, filename string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 统一使用 xxHash 检查内容是否确实发生实质性更改（防止自身 Paste 死循环）
	hash := contentHash(payload, payloadType)
	slog.Debug("剪贴板：handleChange hash 检查", "类型", payloadType, "新hash", hash, "旧hash", m.lastHash, "是否相同", hash == m.lastHash)
	if hash == m.lastHash {
		slog.Debug("剪贴板：hash 相同，跳过", "类型", payloadType)
		return false
	}
	m.lastHash = hash

	if payloadType == constants.TypeFileStub {
		meta := parseFileStubPayloadWithMeta(payload, filename)
		first := ""
		if len(meta.Names) > 0 {
			first = meta.Names[0]
		}
		slog.Debug("剪贴板：检测到文件懒加载占位符", "文件数", meta.Count, "总大小", sizefmt.FormatBytes(meta.TotalBytes), "首文件", first)
	} else if payloadType == constants.TypeFileEager {
		slog.Debug("剪贴板：检测到 file_eager 数据", "文件名", filename, "大小", sizefmt.FormatBytes(int64(sizefmt.EstimatedBase64DecodedSize(payload))))
	} else {
		slog.Debug("剪贴板：检测到更改", "类型", payloadType, "大小", len(payload))
	}

	if m.onCopy != nil {
		m.onCopy(payload, payloadType, filename)
	}
	return true
}

// Paste sets the clipboard content. Updates lastHash to securely prevent self-trigger loop echoing.
func (m *Manager) Paste(payload string, payloadType string, filename string) {
	m.clipboardMu.Lock()
	defer m.clipboardMu.Unlock()
	m.mu.Lock()
	newHash := contentHash(payload, payloadType)
	slog.Debug("剪贴板：Paste 设置 lastHash", "类型", payloadType, "hash", newHash)
	m.lastHash = newHash
	m.mu.Unlock()

	switch payloadType {
	case constants.TypeText:
		if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
			if err := setPlatformText(payload); err != nil {
				slog.Warn("剪贴板：无法写入文本到系统剪贴板", "错误", err)
				return
			}
		} else {
			_, _ = clipboard.Write(context.Background(), clipboard.FmtText, []byte(payload))
		}
		slog.Debug("剪贴板：已粘贴文本", "大小", len(payload))
		if m.notifier != nil {
			m.notifier("ClipCascade", fmt.Sprintf("收到文本剪贴板更新 (%s)", sizefmt.FormatBytes(int64(len(payload)))))
		}
	case constants.TypeImage:
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			slog.Warn("剪贴板：无法解码图像", "错误", err)
			return
		}
		if runtime.GOOS == "darwin" {
			if err := setPlatformImage(data); err != nil {
				slog.Warn("剪贴板：无法写入图像到系统剪贴板", "错误", err)
				return
			}
			m.ignoreCurrentChangeCount()
			m.rememberCurrentImageHash()
		} else if runtime.GOOS == "windows" {
			if err := setPlatformImage(data); err != nil {
				slog.Warn("剪贴板：无法写入图像到系统剪贴板", "错误", err)
				return
			}
		} else if runtime.GOOS == "linux" {
			if err := setPlatformImage(data); err != nil {
				slog.Warn("剪贴板：无法写入图像到系统剪贴板", "错误", err)
				return
			}
		} else {
			_, _ = clipboard.Write(context.Background(), clipboard.FmtImage, data)
		}
		slog.Debug("剪贴板：已粘贴图像", "大小", len(data))
		if m.notifier != nil {
			m.notifier("ClipCascade", fmt.Sprintf("收到图片剪贴板更新 (%s)", sizefmt.FormatBytes(int64(len(data)))))
		}
	case constants.TypeFileStub:
		meta := parseFileStubPayloadWithMeta(payload, filename)
		slog.Info("剪贴板：收到文件懒加载占位符", "文件数", meta.Count, "总大小", sizefmt.FormatBytes(meta.TotalBytes))
		if m.notifier != nil {
			m.notifier("ClipCascade", fmt.Sprintf("收到文件剪贴板更新 (%d 个, %s)", meta.Count, sizefmt.FormatBytes(meta.TotalBytes)))
		}
	case constants.TypeFileEager:
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			slog.Warn("剪贴板：无法解码文件直传数据", "错误", err)
			return
		}
		tempDir := filepath.Join(os.TempDir(), "ClipCascade")
		if err := os.MkdirAll(tempDir, 0o755); err != nil {
			slog.Warn("剪贴板：无法创建临时目录", "错误", err)
			return
		}
		cleanupOldTempFiles(tempDir, tempFileRetention)
		safeName := sanitizeFilename(filename)
		if safeName == "" {
			safeName = "clipcascade-file"
		}
		destPath := filepath.Join(tempDir, safeName)
		if err := os.WriteFile(destPath, data, 0o644); err != nil {
			slog.Warn("剪贴板：无法保存接收文件", "错误", err)
			return
		}
		if err := setPlatformFilePaths([]string{destPath}); err != nil {
			slog.Warn("剪贴板：无法设置文件路径到系统剪贴板", "错误", err)
		}
		size := sizefmt.FormatBytes(int64(len(data)))
		slog.Info("剪贴板：已接收并写入文件到临时目录", "文件名", safeName, "大小", size, "路径", destPath)
		if m.notifier != nil {
			m.notifier("ClipCascade", fmt.Sprintf("收到文件剪贴板更新 (%s)", size))
		}
	default:
		slog.Warn("剪贴板：不支持的数据类型", "类型", payloadType)
	}
}

// CopyHistory restores local content without treating it as a new remote update.
func (m *Manager) CopyHistory(data []byte, payloadType string) error {
	if len(data) == 0 {
		return fmt.Errorf("clipboard history content is empty")
	}
	payload := string(data)
	if payloadType == constants.TypeImage {
		payload = base64.StdEncoding.EncodeToString(data)
	} else if payloadType != constants.TypeText {
		return fmt.Errorf("clipboard history type %q cannot be copied", payloadType)
	}

	m.clipboardMu.Lock()
	defer m.clipboardMu.Unlock()
	m.mu.Lock()
	previousHash := m.lastHash
	m.lastHash = contentHash(payload, payloadType)
	m.mu.Unlock()

	var err error
	if payloadType == constants.TypeText {
		if runtime.GOOS == "windows" {
			_, err = clipboard.Write(context.Background(), clipboard.FmtText, data)
		} else {
			err = setPlatformText(payload)
		}
	} else {
		err = setPlatformImage(data)
	}
	if err != nil {
		m.mu.Lock()
		m.lastHash = previousHash
		m.mu.Unlock()
		return err
	}
	m.ignoreCurrentChangeCount()
	if payloadType == constants.TypeImage && runtime.GOOS == "darwin" {
		m.rememberCurrentImageHash()
	}
	return nil
}

func contentHash(payload string, payloadType string) uint64 {
	if payloadType == constants.TypeFileStub {
		if hash, ok := fileStubContentHash(payload); ok {
			return hash
		}
		return pkgcrypto.XXHash64(payload)
	}
	if payloadType != constants.TypeImage {
		return pkgcrypto.XXHash64(payload)
	}

	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) == 0 {
		return pkgcrypto.XXHash64(payload)
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return pkgcrypto.XXHash64Bytes(data)
	}

	bounds := img.Bounds()
	rgba := image.NewNRGBA(bounds)
	draw.Draw(rgba, bounds, img, bounds.Min, draw.Src)

	hasher := pkgcrypto.NewXXHash64()
	var dims [16]byte
	binary.BigEndian.PutUint64(dims[:8], uint64(bounds.Dx()))
	binary.BigEndian.PutUint64(dims[8:], uint64(bounds.Dy()))
	_, _ = hasher.Write(dims[:])
	_, _ = hasher.Write(rgba.Pix)
	return hasher.Sum64()
}

func fileStubContentHash(payload string) (uint64, bool) {
	lines := strings.Split(payload, "\n")
	paths := make([]string, 0, len(lines))
	for _, line := range lines {
		path := strings.TrimSpace(line)
		if path != "" {
			paths = append(paths, path)
		}
	}
	if len(paths) != 1 {
		return 0, false
	}

	path := filepath.Clean(paths[0])
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0, false
	}

	hasher := pkgcrypto.NewXXHash64()
	_, _ = fmt.Fprintf(hasher, "file:%d:", info.Size())
	if info.Size() <= constants.DefaultFileAutoRelayMaxBytes {
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, false
		}
		_, _ = hasher.Write(data)
		return hasher.Sum64(), true
	}
	_, _ = hasher.Write([]byte(path))
	return hasher.Sum64(), true
}

func buildFileStubPayload(paths []string) string {
	normalized := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		normalized = append(normalized, p)
	}
	// 发送端优先使用旧版兼容格式（换行分隔路径），保证与历史客户端互通。
	// 新版接收端仍支持解析 JSON file_stub（用于未来协议升级）。
	return strings.Join(normalized, "\n")
}

func buildFileStubMeta(paths []string) string {
	meta := fileStubPayload{
		Names: make([]string, 0, len(paths)),
		Lazy:  true,
	}
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		meta.Count++
		name := filepath.Base(p)
		if name == "" || name == "." || name == string(os.PathSeparator) {
			name = "unknown"
		}
		meta.Names = append(meta.Names, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			meta.TotalBytes += info.Size()
		}
	}
	if meta.Count == 0 {
		return ""
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return ""
	}
	return string(data)
}

func buildFileEagerPayload(path string) (payload string, filename string, ok bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", "", false
	}
	const maxEagerBytes = constants.DefaultFileEagerThresholdBytes
	if info.Size() <= 0 || info.Size() > maxEagerBytes {
		return "", "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	return base64.StdEncoding.EncodeToString(data), filepath.Base(path), true
}

func parseFileStubPayload(payload string) fileStubPayload {
	return parseFileStubPayloadWithMeta(payload, "")
}

func parseFileStubPayloadWithMeta(payload string, metaRaw string) fileStubPayload {
	var meta fileStubPayload
	if err := json.Unmarshal([]byte(metaRaw), &meta); err == nil && meta.Count > 0 {
		return meta
	}
	if err := json.Unmarshal([]byte(payload), &meta); err == nil && meta.Count > 0 {
		return meta
	}
	// 兼容旧格式: 换行分隔路径
	lines := strings.Split(payload, "\n")
	meta.Lazy = true
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		meta.Count++
		meta.Names = append(meta.Names, filepath.Base(line))
		if info, err := os.Stat(line); err == nil && !info.IsDir() {
			meta.TotalBytes += info.Size()
		}
	}
	return meta
}

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "\x00", "")
	if name == "." || name == string(os.PathSeparator) {
		return ""
	}
	return name
}

func cleanupOldTempFiles(dir string, olderThan time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-olderThan)
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().After(cutoff) {
			continue
		}
		if entry.IsDir() {
			_ = os.RemoveAll(path)
		} else {
			_ = os.Remove(path)
		}
	}
}

// PasteLocalFile 将现有本地文件路径写入系统剪贴板。
func (m *Manager) PasteLocalFile(path string) error {
	m.clipboardMu.Lock()
	defer m.clipboardMu.Unlock()
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("empty path")
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	m.mu.Lock()
	m.lastHash = fileClipboardHash([]string{path})
	m.mu.Unlock()
	if err := setPlatformFilePaths([]string{path}); err != nil {
		return err
	}
	m.ignoreCurrentChangeCount()
	if m.notifier != nil {
		m.notifier("ClipCascade", fmt.Sprintf("收到文件并写入剪贴板 (%s)", filepath.Base(path)))
	}
	return nil
}

func fileClipboardHash(paths []string) uint64 {
	payload, _, eager := fileClipboardPayload(paths)
	if eager {
		return contentHash(payload, constants.TypeFileEager)
	}
	return contentHash(payload, constants.TypeFileStub)
}

func fileClipboardPayload(paths []string) (payload string, filenameOrMeta string, eager bool) {
	if len(paths) == 1 {
		if payload, name, ok := buildFileEagerPayload(paths[0]); ok {
			return payload, name, true
		}
	}
	return buildFileStubPayload(paths), buildFileStubMeta(paths), false
}

func (m *Manager) rememberCurrentImageHash() {
	data, err := getPlatformImage()
	if err != nil || len(data) == 0 {
		return
	}
	hash := contentHash(base64.StdEncoding.EncodeToString(data), constants.TypeImage)
	m.mu.Lock()
	m.lastHash = hash
	m.mu.Unlock()
}

func (m *Manager) ignoreCurrentChangeCount() {
	if runtime.GOOS != "darwin" {
		return
	}
	count := getPlatformChangeCount()
	if count <= 0 {
		return
	}
	m.mu.Lock()
	if m.ignoreChangeCounts == nil {
		m.ignoreChangeCounts = make(map[int64]struct{})
	}
	m.ignoreChangeCounts[count] = struct{}{}
	m.mu.Unlock()
}

func (m *Manager) consumeIgnoredChangeCount(count int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.ignoreChangeCounts[count]; !ok {
		return false
	}
	delete(m.ignoreChangeCounts, count)
	slog.Debug("剪贴板：忽略本进程写入触发的剪贴板 changeCount", "count", count)
	return true
}
