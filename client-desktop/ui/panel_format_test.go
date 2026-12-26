package ui

import (
	"testing"

	"github.com/clipcascade/desktop/traymodel"
)

func TestClassifyAndFormatItems(t *testing.T) {
	urlItem := traymodel.HistoryItem{
		Type:      "text",
		Text:      "https://github.com/Chaoleme-Studio/ClipCascade_go",
		Preview:   "https://github.com/Chaoleme-Studio/ClipCascade_go",
		Direction: "sent",
		TimeLabel: "15:04:22",
		CharCount: 49,
	}
	if got := ClassifyItem(urlItem); got != VisualKindURL {
		t.Fatalf("expected VisualKindURL, got %v", got)
	}
	if meta := ItemRowMeta(urlItem, VisualKindURL); meta != "↑ 链接 · 15:04 · github.com" {
		t.Fatalf("unexpected url meta: %q", meta)
	}

	codeItem := traymodel.HistoryItem{
		Type:      "text",
		Text:      "func main() {\n\tfmt.Println(\"hi\")\n}",
		Preview:   "func main() {",
		Direction: "received",
		TimeLabel: "15:05:10",
		CharCount: 34,
	}
	if got := ClassifyItem(codeItem); got != VisualKindCode {
		t.Fatalf("expected VisualKindCode, got %v", got)
	}
	if meta := ItemPreviewMeta(codeItem, VisualKindCode); meta != "跨端接收 · 15:05:10 · 34 字" {
		t.Fatalf("unexpected preview meta: %q", meta)
	}

	imgItem := traymodel.HistoryItem{
		Type:        "image",
		Preview:     "Image",
		DisplaySize: "1.4 MB",
		Direction:   "received",
		TimeLabel:   "14:58:00",
	}
	if title := ItemDisplayTitle(imgItem, VisualKindImage); title != "剪贴板图片 (1.4 MB)" {
		t.Fatalf("unexpected image title: %q", title)
	}
}

func TestFilterHistoryByTypeAndQuery(t *testing.T) {
	items := []traymodel.HistoryItem{
		{ID: "1", Type: "text", Text: "hello world", Preview: "hello world"},
		{ID: "2", Type: "image", Preview: "screenshot.png", FileName: "screenshot.png"},
		{ID: "3", Type: "file", FileName: "report.pdf", Preview: "report.pdf"},
	}
	if got := FilterHistoryByTypeAndQuery(items, 0, "", 50); len(got) != 3 {
		t.Fatalf("expected 3 items, got %d", len(got))
	}
	if got := FilterHistoryByTypeAndQuery(items, 2, "", 50); len(got) != 1 || got[0].ID != "2" {
		t.Fatalf("expected only image item, got %+v", got)
	}
	if got := FilterHistoryByTypeAndQuery(items, 3, "report", 50); len(got) != 1 || got[0].ID != "3" {
		t.Fatalf("expected only matching file item, got %+v", got)
	}
}

func TestScaleDIP(t *testing.T) {
	if got := ScaleDIP(100, 96); got != 100 {
		t.Fatalf("expected 100 at 96dpi, got %d", got)
	}
	if got := ScaleDIP(100, 144); got != 150 {
		t.Fatalf("expected 150 at 144dpi, got %d", got)
	}
	if got := ScaleDIP(56, 192); got != 112 {
		t.Fatalf("expected 112 at 192dpi, got %d", got)
	}
}
