// Package traymodel contains the data displayed in the system tray.
package traymodel

import "strings"

type HistoryItem struct {
	ID          string `json:"id"`
	Preview     string `json:"preview"`
	Text        string `json:"text"`
	Type        string `json:"type"`
	Direction   string `json:"direction,omitempty"`
	TimeLabel   string `json:"timeLabel,omitempty"`
	CharCount   int    `json:"charCount,omitempty"`
	FileName    string `json:"fileName,omitempty"`
	ImagePath   string `json:"imagePath,omitempty"`
	DisplaySize string `json:"displaySize,omitempty"`
	Legacy      bool   `json:"legacy,omitempty"`
}

// Filter returns matching items in their original order, up to limit.
func Filter(items []HistoryItem, query string, limit int) []HistoryItem {
	query = strings.ToLower(strings.TrimSpace(query))
	filtered := make([]HistoryItem, 0, len(items))
	for _, item := range items {
		if query != "" && !strings.Contains(strings.ToLower(item.Text), query) &&
			!strings.Contains(strings.ToLower(item.FileName), query) {
			continue
		}
		filtered = append(filtered, item)
		if limit > 0 && len(filtered) >= limit {
			break
		}
	}
	return filtered
}
