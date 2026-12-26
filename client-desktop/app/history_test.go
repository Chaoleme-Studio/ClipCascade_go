package app

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clipcascade/desktop/config"
	"github.com/clipcascade/desktop/traymodel"
	"github.com/clipcascade/pkg/constants"
)

func testHistoryApplication(t *testing.T) *Application {
	t.Helper()
	dir := t.TempDir()
	return &Application{
		cfg:          &config.Config{},
		historyStore: &historyStore{path: filepath.Join(dir, "history.json"), imageDir: filepath.Join(dir, "images")},
		state:        newAppState(nil),
	}
}

func TestHistoryRecordsFullOfflineTextBeforeSendFilter(t *testing.T) {
	a := testHistoryApplication(t)
	original := "  第一行\n" + strings.Repeat("界", 600) + "\nunique-ending  "
	a.onCopy(original, constants.TypeText, "")
	if len(a.state.history) != 1 {
		t.Fatalf("got %d history entries, want one", len(a.state.history))
	}
	item := a.state.history[0]
	if item.TextContent() != original || item.Direction != "local" {
		t.Fatal("history did not retain the original offline text")
	}
	if len(a.pendingSends) != 0 {
		t.Fatal("disabled send filter should still prevent sending")
	}
	if got := traymodel.Filter(a.TrayHistory(), "UNIQUE-ending", 20); len(got) != 1 {
		t.Fatal("search must include the portion beyond the preview")
	}
	loaded := a.historyStore.Load()
	if len(loaded) != 1 || loaded[0].TextContent() != original {
		t.Fatal("the complete original text must survive a reload")
	}
	info, err := os.Stat(a.historyStore.path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("history file permissions are too broad: %v", info.Mode().Perm())
	}
}

func TestHistoryRetainsImagesUntilEntriesAreRemoved(t *testing.T) {
	a := testHistoryApplication(t)
	for _, value := range []string{"first image", "second image"} {
		a.appendHistory(base64.StdEncoding.EncodeToString([]byte(value)), constants.TypeImage, "", "local")
	}
	if len(a.state.history) != 2 {
		t.Fatalf("distinct images should create distinct entries, got %d", len(a.state.history))
	}
	imagePath := a.state.history[1].ImagePath
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(imagePath, old, old); err != nil {
		t.Fatal(err)
	}
	a.historyStore.CleanupImages(a.state.history)
	if _, err := os.Stat(imagePath); err != nil {
		t.Fatalf("referenced old image was deleted: %v", err)
	}
	for i := 0; i < historyLimit; i++ {
		a.appendHistory(fmt.Sprintf("entry %d", i), constants.TypeText, "", "local")
	}
	if _, err := os.Stat(imagePath); !os.IsNotExist(err) {
		t.Fatalf("evicted image should be removed, got %v", err)
	}
	if err := a.ClearHistory(); err != nil {
		t.Fatal(err)
	}
	if len(a.state.history) != 0 || len(a.historyStore.Load()) != 0 {
		t.Fatal("cleared history must remain empty after reload")
	}
}

func TestHistoryReadsLegacyAndProtectsCorruptFile(t *testing.T) {
	a := testHistoryApplication(t)
	legacy := `[{"id":"old","type":"text","text":"previous preview"}]`
	if err := os.WriteFile(a.historyStore.path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	items := a.historyStore.Load()
	if len(items) != 1 || !items[0].IsLegacyText() || items[0].TextContent() != "previous preview" {
		t.Fatal("legacy history should remain usable as a saved preview")
	}
	corrupt := []byte(`[{broken`)
	if err := os.WriteFile(a.historyStore.path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = a.historyStore.Load()
	a.appendHistory("new text", constants.TypeText, "", "local")
	after, err := os.ReadFile(a.historyStore.path)
	if err != nil || string(after) != string(corrupt) {
		t.Fatalf("corrupt history must not be overwritten: %q, %v", after, err)
	}
}

func TestConcurrentHistoryUpdatesPersistInOrder(t *testing.T) {
	a := testHistoryApplication(t)
	var group sync.WaitGroup
	for i := 0; i < 30; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			a.appendHistory(fmt.Sprintf("item %d", i), constants.TypeText, "", "local")
		}(i)
	}
	group.Wait()
	disk := a.historyStore.Load()
	if len(disk) != 30 || len(a.state.history) != len(disk) {
		t.Fatalf("concurrent history was lost: memory=%d disk=%d", len(a.state.history), len(disk))
	}
	for i := range disk {
		if disk[i].ID != a.state.history[i].ID {
			t.Fatalf("disk history order differs at index %d", i)
		}
	}
}

func TestSeparateClientsPreserveSharedHistory(t *testing.T) {
	first := testHistoryApplication(t)
	second := &Application{
		cfg: &config.Config{},
		historyStore: &historyStore{
			path:     first.historyStore.path,
			imageDir: first.historyStore.imageDir,
		},
		state: newAppState(nil),
	}
	var group sync.WaitGroup
	for i := 0; i < 30; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			client := first
			if i%2 == 0 {
				client = second
			}
			client.appendHistory(fmt.Sprintf("shared %d", i), constants.TypeText, "", "local")
		}(i)
	}
	group.Wait()
	if got := len(first.TrayHistory()); got != 30 {
		t.Fatalf("first client sees %d shared entries, want 30", got)
	}
	if got := len(second.TrayHistory()); got != 30 {
		t.Fatalf("second client sees %d shared entries, want 30", got)
	}
	if err := first.ClearHistory(); err != nil {
		t.Fatal(err)
	}
	if got := len(second.TrayHistory()); got != 0 {
		t.Fatalf("second client sees %d entries after clear, want 0", got)
	}
}

func TestCopyHistoryExplainsUnavailableItems(t *testing.T) {
	a := testHistoryApplication(t)
	if err := a.CopyHistory("missing"); err == nil {
		t.Fatal("missing history should report an error")
	}
	a.appendHistory("file content", constants.TypeFileEager, "example.txt", "local")
	if err := a.CopyHistory(a.state.history[0].ID); err == nil || !strings.Contains(err.Error(), "摘要") {
		t.Fatalf("file summaries should report that they cannot be copied: %v", err)
	}
}
