package app

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/clipcascade/pkg/constants"
	"github.com/clipcascade/pkg/sizefmt"

	"github.com/clipcascade/desktop/config"
	"github.com/clipcascade/desktop/transfer"
	"github.com/clipcascade/desktop/traymodel"
	"github.com/google/uuid"
)

const historyLimit = 50

type HistoryItem struct {
	ID          string    `json:"id"`
	Text        string    `json:"text"`
	FullText    string    `json:"full_text,omitempty"`
	Type        string    `json:"type"`
	Direction   string    `json:"direction"`
	FileName    string    `json:"file_name,omitempty"`
	ImagePath   string    `json:"image_path,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	DisplaySize string    `json:"display_size,omitempty"`
	ContentHash string    `json:"content_hash,omitempty"`
}

// TextContent returns the original text when it was saved, or the legacy preview.
func (item HistoryItem) TextContent() string {
	if item.FullText != "" {
		return item.FullText
	}
	return item.Text
}

func (item HistoryItem) IsLegacyText() bool {
	return item.Type == constants.TypeText && item.FullText == ""
}

type DeviceCounts struct {
	OnlineDevices int
	SyncTargets   int
	UpdatedAt     time.Time
}

type Snapshot struct {
	Status       string
	StatusText   string
	StatusDetail string
	StatusAt     time.Time

	ServerURL     string
	Username      string
	E2EEEnabled   bool
	P2PEnabled    bool
	AutoReconnect bool
	StunURL       string

	Connected bool
	Devices   DeviceCounts
	LastEvent string
	History   []HistoryItem
	Transfers []transfer.Task
}

type historyStore struct {
	path     string
	imageDir string
	loadErr  error
	fileInfo os.FileInfo
}

type appState struct {
	mu           sync.RWMutex
	status       string
	statusText   string
	statusDetail string
	statusAt     time.Time
	devices      DeviceCounts
	lastEvent    string
	history      []HistoryItem
}

func newHistoryStore() *historyStore {
	dir := config.ConfigDir()
	return &historyStore{
		path:     filepath.Join(dir, "history.json"),
		imageDir: filepath.Join(dir, "history-images"),
	}
}

func (s *historyStore) Load() []HistoryItem {
	s.loadErr = nil
	data, err := os.ReadFile(s.path)
	if err != nil {
		s.fileInfo = nil
		if !os.IsNotExist(err) {
			s.loadErr = err
			slog.Warn("读取剪贴板历史失败", "error", err)
		}
		return nil
	}
	var items []HistoryItem
	if err := json.Unmarshal(data, &items); err != nil {
		s.fileInfo, _ = os.Stat(s.path)
		s.loadErr = fmt.Errorf("invalid history file: %w", err)
		slog.Warn("读取剪贴板历史失败", "error", s.loadErr)
		return nil
	}
	if len(items) > historyLimit {
		items = items[:historyLimit]
	}
	s.fileInfo, _ = os.Stat(s.path)
	return items
}

func (s *historyStore) changed() bool {
	info, err := os.Stat(s.path)
	if os.IsNotExist(err) {
		return s.fileInfo != nil
	}
	if err != nil || s.fileInfo == nil {
		return true
	}
	return !os.SameFile(info, s.fileInfo) || info.Size() != s.fileInfo.Size() || !info.ModTime().Equal(s.fileInfo.ModTime())
}

func (s *historyStore) locked(fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := lockHistory(file); err != nil {
		return err
	}
	defer unlockHistory(file)
	return fn()
}

func (s *historyStore) Save(items []HistoryItem) error {
	if s.loadErr != nil {
		return s.loadErr
	}
	if len(items) > historyLimit {
		items = items[:historyLimit]
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".history-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	s.fileInfo, _ = os.Stat(s.path)
	return nil
}

func (s *historyStore) SaveImage(payload string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) == 0 {
		return "", fmt.Errorf("invalid history image")
	}
	if err := os.MkdirAll(s.imageDir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(s.imageDir, uuid.NewString()+".img")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// CleanupImages keeps images referenced by history and removes orphaned files.
func (s *historyStore) CleanupImages(items []HistoryItem) {
	if s.loadErr != nil {
		return
	}
	entries, err := os.ReadDir(s.imageDir)
	if err != nil {
		return
	}
	referenced := make(map[string]bool, len(items))
	for _, item := range items {
		if item.ImagePath != "" {
			referenced[filepath.Clean(item.ImagePath)] = true
		}
	}
	for _, e := range entries {
		path := filepath.Join(s.imageDir, e.Name())
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".img") && !referenced[filepath.Clean(path)] {
			_ = os.Remove(path)
		}
	}
}

func newAppState(history []HistoryItem) appState {
	last := "最近事件：暂无同步记录"
	if len(history) > 0 {
		last = formatHistoryEvent(history[0])
	}
	return appState{
		status:       "disconnected",
		statusText:   "Disconnected",
		statusDetail: "未连接",
		statusAt:     time.Now(),
		lastEvent:    last,
		history:      history,
	}
}

func (a *Application) setStatus(status string) {
	a.state.mu.Lock()
	a.state.status = status
	a.state.statusText = status
	a.state.statusDetail = statusDetail(status)
	a.state.statusAt = time.Now()
	a.state.mu.Unlock()

	if a.tray != nil {
		a.tray.SetStatus(status)
	}
}

func (a *Application) setDeviceCounts(online, targets int) {
	a.state.mu.Lock()
	a.state.devices = DeviceCounts{
		OnlineDevices: online,
		SyncTargets:   targets,
		UpdatedAt:     time.Now(),
	}
	a.state.mu.Unlock()
}

func (a *Application) appendHistory(payload string, payloadType string, filename string, direction string) {
	if a.historyStore == nil {
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(payloadType+"\x00"+filename+"\x00"+payload)))
	a.state.mu.Lock()
	defer a.state.mu.Unlock()
	err := a.historyStore.locked(func() error {
		current := a.historyStore.Load()
		if a.historyStore.loadErr != nil {
			return a.historyStore.loadErr
		}
		if len(current) > 0 && current[0].ContentHash == hash && current[0].Direction == direction {
			a.state.history = current
			a.state.lastEvent = formatHistoryEvent(current[0])
			return nil
		}
		item, err := a.historyItem(payload, payloadType, filename, direction)
		if err != nil {
			return err
		}
		item.ContentHash = hash
		if item.Text == "" && item.FullText == "" && item.ImagePath == "" && item.FileName == "" {
			return nil
		}
		items := append([]HistoryItem{item}, current...)
		if len(items) > historyLimit {
			items = items[:historyLimit]
		}
		if err := a.historyStore.Save(items); err != nil {
			if item.ImagePath != "" {
				_ = os.Remove(item.ImagePath)
			}
			return err
		}
		a.state.history = items
		a.state.lastEvent = formatHistoryEvent(item)
		a.historyStore.CleanupImages(items)
		return nil
	})
	if err != nil {
		slog.Warn("保存剪贴板历史失败", "error", err)
	}
}

func (a *Application) historyItem(payload string, payloadType string, filename string, direction string) (HistoryItem, error) {
	now := time.Now()
	item := HistoryItem{
		ID:        uuid.NewString(),
		Type:      payloadType,
		Direction: direction,
		FileName:  strings.TrimSpace(filename),
		CreatedAt: now,
	}

	switch payloadType {
	case constants.TypeText:
		item.Text = compactText(payload, 500)
		item.FullText = payload
	case constants.TypeImage:
		item.Text = "图片"
		var err error
		item.ImagePath, err = a.historyStore.SaveImage(payload)
		if err != nil {
			return HistoryItem{}, err
		}
		item.DisplaySize = sizefmt.FormatBytes(int64(sizefmt.EstimatedBase64DecodedSize(payload)))
	case constants.TypeFileEager:
		item.Text = "文件：" + fallbackName(filename, "文件")
		item.DisplaySize = sizefmt.FormatBytes(int64(sizefmt.EstimatedBase64DecodedSize(payload)))
	case constants.TypeFileStub, constants.TypeFiles:
		item.Text = "大文件：" + summarizeFileStub(payload, filename)
	case constants.TypeFileOffer:
		var offer transfer.FileOfferPayload
		if err := json.Unmarshal([]byte(payload), &offer); err == nil {
			item.FileName = offer.FileName
			item.Text = "文件：" + fallbackName(offer.FileName, "文件")
			item.DisplaySize = sizefmt.FormatBytes(offer.FileSize)
		} else {
			item.Text = "文件"
		}
	default:
		item.Text = compactText(payload, 160)
	}
	return item, nil
}

func (a *Application) ClearHistory() error {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()
	return a.historyStore.locked(func() error {
		_ = a.historyStore.Load()
		if err := a.historyStore.Save(nil); err != nil {
			return err
		}
		a.state.history = nil
		a.state.lastEvent = "最近事件：暂无同步记录"
		a.historyStore.CleanupImages(nil)
		return nil
	})
}

// refreshHistory incorporates changes written by another desktop process.
func (a *Application) refreshHistory(force, cleanup bool) {
	if a.historyStore == nil {
		return
	}
	a.state.mu.Lock()
	defer a.state.mu.Unlock()
	if !force && !a.historyStore.changed() {
		return
	}
	if err := a.historyStore.locked(func() error {
		items := a.historyStore.Load()
		if a.historyStore.loadErr != nil {
			return a.historyStore.loadErr
		}
		a.state.history = items
		a.state.lastEvent = "最近事件：暂无同步记录"
		if len(items) > 0 {
			a.state.lastEvent = formatHistoryEvent(items[0])
		}
		if cleanup {
			a.historyStore.CleanupImages(items)
		}
		return nil
	}); err != nil {
		slog.Warn("读取剪贴板历史失败", "error", err)
	}
}

// CopyHistory restores a history item to the system clipboard by its stable ID.
func (a *Application) CopyHistory(id string) error {
	a.refreshHistory(false, false)
	a.state.mu.RLock()
	var selected HistoryItem
	for _, item := range a.state.history {
		if item.ID == id {
			selected = item
			break
		}
	}
	a.state.mu.RUnlock()
	if selected.ID == "" {
		return fmt.Errorf("历史记录已不存在")
	}

	switch selected.Type {
	case constants.TypeText:
		return a.clip.CopyHistory([]byte(selected.TextContent()), selected.Type)
	case constants.TypeImage:
		data, err := os.ReadFile(selected.ImagePath)
		if err != nil {
			return fmt.Errorf("历史图片不可用: %w", err)
		}
		return a.clip.CopyHistory(data, selected.Type)
	default:
		return fmt.Errorf("该文件历史只保存了摘要，无法复制")
	}
}

// TrayHistory returns the history in the format used by the native tray panel.
func (a *Application) TrayHistory() []traymodel.HistoryItem {
	a.refreshHistory(false, false)
	a.state.mu.RLock()
	defer a.state.mu.RUnlock()
	items := make([]traymodel.HistoryItem, 0, len(a.state.history))
	for _, item := range a.state.history {
		text := item.TextContent()
		timeLabel := ""
		if !item.CreatedAt.IsZero() {
			timeLabel = item.CreatedAt.Format("15:04:05")
		}
		items = append(items, traymodel.HistoryItem{
			ID: item.ID, Preview: item.Text, Text: text, Type: item.Type,
			Direction: item.Direction, TimeLabel: timeLabel, CharCount: len([]rune(text)),
			FileName: item.FileName, ImagePath: item.ImagePath, DisplaySize: item.DisplaySize,
			Legacy: item.IsLegacyText(),
		})
	}
	return items
}

func (a *Application) Snapshot() Snapshot {
	a.refreshHistory(false, false)
	a.state.mu.RLock()
	state := Snapshot{
		Status:       a.state.status,
		StatusText:   a.state.statusText,
		StatusDetail: a.state.statusDetail,
		StatusAt:     a.state.statusAt,
		Devices:      a.state.devices,
		LastEvent:    a.state.lastEvent,
		History:      append([]HistoryItem(nil), a.state.history...),
	}
	a.state.mu.RUnlock()

	state.ServerURL = a.cfg.ServerURL
	state.Username = a.cfg.Username
	state.E2EEEnabled = a.cfg.E2EEEnabled
	state.P2PEnabled = a.cfg.P2PEnabled
	state.AutoReconnect = a.cfg.AutoReconnect
	state.StunURL = a.cfg.StunURL
	state.Connected = a.IsConnected()
	if a.transferMgr != nil {
		state.Transfers = a.transferMgr.Snapshot()
	}
	return state
}

func (a *Application) IsConnected() bool {
	stomp := a.currentStomp()
	return stomp != nil && stomp.IsConnected()
}

func statusDetail(status string) string {
	switch status {
	case "Connecting...":
		return "正在连接服务器"
	case "Connected ✓":
		return "实时同步已启动"
	case "Reconnecting...":
		return "连接中断，正在自动重连"
	case "Disconnected":
		return "已断开连接"
	case "Login Failed":
		return "登录失败，请检查服务器地址、账号或密码"
	case "WS Failed":
		return "WebSocket 连接失败"
	case "Key Error":
		return "端到端加密密钥派生失败"
	case "Clipboard Error":
		return "剪贴板初始化失败"
	case "Transfer Failed":
		return "文件传输失败"
	case "Deferred File Ready":
		return "大文件已登记到服务端"
	default:
		if strings.TrimSpace(status) == "" {
			return "未连接"
		}
		return status
	}
}

func formatHistoryEvent(item HistoryItem) string {
	direction := "接收"
	if item.Direction == "local" {
		direction = "本机复制"
	} else if item.Direction == "sent" {
		direction = "发送"
	}
	kind := "文本"
	switch item.Type {
	case constants.TypeImage:
		kind = "图片"
	case constants.TypeFileEager, constants.TypeFileStub, constants.TypeFiles, constants.TypeFileOffer:
		kind = "文件"
	}
	return fmt.Sprintf("最近事件：%s%s %s", direction, kind, item.CreatedAt.Format("15:04:05"))
}

func compactText(text string, limit int) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if limit <= 0 || len([]rune(text)) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit]) + "..."
}

func fallbackName(name string, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fallback
	}
	return name
}

func summarizeFileStub(payload string, meta string) string {
	if strings.TrimSpace(meta) != "" {
		var decoded struct {
			Count      int      `json:"count"`
			TotalBytes int64    `json:"total_bytes"`
			Names      []string `json:"names"`
		}
		if err := json.Unmarshal([]byte(meta), &decoded); err == nil && decoded.Count > 0 {
			if len(decoded.Names) > 0 {
				return decoded.Names[0]
			}
			return fmt.Sprintf("%d 个文件", decoded.Count)
		}
	}
	lines := strings.FieldsFunc(payload, func(r rune) bool { return r == '\n' || r == '\r' })
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			return filepath.Base(line)
		}
	}
	return "文件"
}
