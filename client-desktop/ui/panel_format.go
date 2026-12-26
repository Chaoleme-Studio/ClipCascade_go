package ui

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/clipcascade/desktop/traymodel"
)

// ItemVisualKind classifies clipboard items for rich list tiles and preview headers.
type ItemVisualKind int

const (
	VisualKindText ItemVisualKind = iota
	VisualKindURL
	VisualKindCode
	VisualKindImage
	VisualKindFile
)

// ClassifyItem determines the visual presentation category of a history item.
func ClassifyItem(item traymodel.HistoryItem) ItemVisualKind {
	switch item.Type {
	case "image":
		return VisualKindImage
	case "text":
		text := item.Text
		if text == "" {
			text = item.Preview
		}
		if IsURLText(text) {
			return VisualKindURL
		}
		if IsCodeText(text) {
			return VisualKindCode
		}
		return VisualKindText
	default:
		return VisualKindFile
	}
}

// KindLabel returns the concise Chinese display badge for a visual kind.
func KindLabel(kind ItemVisualKind) string {
	switch kind {
	case VisualKindURL:
		return "链接"
	case VisualKindCode:
		return "代码"
	case VisualKindImage:
		return "图片"
	case VisualKindFile:
		return "文件"
	default:
		return "文本"
	}
}

// IsURLText reports whether text is a single-token http/https URL.
func IsURLText(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || len(trimmed) > 2048 {
		return false
	}
	if strings.IndexFunc(trimmed, unicode.IsSpace) >= 0 {
		return false
	}
	return strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://")
}

// IsCodeText heuristically detects structured code, JSON, SQL, or shell commands.
func IsCodeText(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
		(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) ||
		strings.HasPrefix(trimmed, "#!/") ||
		strings.HasPrefix(trimmed, "<html") ||
		strings.HasPrefix(trimmed, "<!DOCTYPE") {
		return true
	}
	markers := []string{
		"func ", "function ", "const ", "import ", "export ", "package ",
		"SELECT ", "CREATE TABLE", "class ", "struct ", "impl ", "def ",
		"return ", "curl ", "docker ", "git ", "kubectl ", "ssh ",
	}
	for _, marker := range markers {
		if strings.Contains(trimmed, marker) {
			return true
		}
	}
	if strings.Count(trimmed, "\n") >= 2 &&
		(strings.Contains(trimmed, "{") || strings.Contains(trimmed, ";") ||
			strings.Contains(trimmed, "=>") || strings.Contains(trimmed, ":=")) {
		return true
	}
	return false
}

// CleanSingleLine collapses whitespace and newlines for clean 1-line list rows.
func CleanSingleLine(raw string) string {
	fields := strings.Fields(strings.ReplaceAll(raw, "\x00", ""))
	if len(fields) > 40 {
		fields = fields[:40]
	}
	return strings.Join(fields, " ")
}

// ShortURLHost extracts the hostname from a URL string for compact metadata.
func ShortURLHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Host
}

// ItemDisplayTitle formats the primary single-line title shown in a list card.
func ItemDisplayTitle(item traymodel.HistoryItem, kind ItemVisualKind) string {
	switch kind {
	case VisualKindImage:
		if name := CleanSingleLine(item.FileName); name != "" {
			return name
		}
		preview := CleanSingleLine(item.Preview)
		if preview != "" && preview != "Image" && preview != "[图片]" {
			return preview
		}
		if item.DisplaySize != "" {
			return fmt.Sprintf("剪贴板图片 (%s)", item.DisplaySize)
		}
		return "剪贴板图片"
	case VisualKindFile:
		if name := CleanSingleLine(item.FileName); name != "" {
			return name
		}
		if preview := CleanSingleLine(item.Preview); preview != "" {
			return preview
		}
		return "未命名文件"
	default:
		title := CleanSingleLine(item.Preview)
		if title == "" {
			title = CleanSingleLine(item.Text)
		}
		if title == "" {
			return "(空白文本)"
		}
		return title
	}
}

// ItemRowMeta formats the secondary metadata line shown in a list card.
func ItemRowMeta(item traymodel.HistoryItem, kind ItemVisualKind) string {
	arrow := "↓"
	switch item.Direction {
	case "sent":
		arrow = "↑"
	case "local":
		arrow = "·"
	}
	parts := []string{arrow + " " + KindLabel(kind)}
	if t := item.TimeLabel; len(t) >= 5 {
		parts = append(parts, t[:5])
	} else if t != "" {
		parts = append(parts, t)
	}
	switch kind {
	case VisualKindURL:
		full := item.Text
		if full == "" {
			full = item.Preview
		}
		if host := ShortURLHost(full); host != "" {
			parts = append(parts, host)
		}
	case VisualKindImage, VisualKindFile:
		if item.DisplaySize != "" {
			parts = append(parts, item.DisplaySize)
		}
	default:
		if item.CharCount > 0 {
			parts = append(parts, fmt.Sprintf("%d 字", item.CharCount))
		}
	}
	return strings.Join(parts, " · ")
}

// ItemPreviewMeta formats the header metadata string inside the right preview card.
func ItemPreviewMeta(item traymodel.HistoryItem, kind ItemVisualKind) string {
	dirLabel := "跨端接收"
	switch item.Direction {
	case "sent":
		dirLabel = "本机发送"
	case "local":
		dirLabel = "本机记录"
	}
	parts := []string{dirLabel}
	if item.TimeLabel != "" {
		parts = append(parts, item.TimeLabel)
	}
	if item.DisplaySize != "" {
		parts = append(parts, item.DisplaySize)
	} else if item.Type == "text" && item.CharCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 字", item.CharCount))
	}
	return strings.Join(parts, " · ")
}

// FilterHistoryByTypeAndQuery applies the type tab (0=all, 1=text, 2=image, 3=file) and search query.
func FilterHistoryByTypeAndQuery(items []traymodel.HistoryItem, typeTab int, query string, limit int) []traymodel.HistoryItem {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]traymodel.HistoryItem, 0, min(len(items), limit))
	for _, item := range items {
		switch typeTab {
		case 1:
			if item.Type != "text" {
				continue
			}
		case 2:
			if item.Type != "image" {
				continue
			}
		case 3:
			if item.Type == "text" || item.Type == "image" {
				continue
			}
		}
		if q != "" &&
			!strings.Contains(strings.ToLower(item.Text), q) &&
			!strings.Contains(strings.ToLower(item.FileName), q) &&
			!strings.Contains(strings.ToLower(item.Preview), q) {
			continue
		}
		out = append(out, item)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// ScaleDIP scales a 96-DPI logical measurement to physical pixels for the given DPI.
func ScaleDIP(dip int, dpi uint32) int {
	if dpi == 0 {
		dpi = 96
	}
	return (dip*int(dpi) + 48) / 96
}
