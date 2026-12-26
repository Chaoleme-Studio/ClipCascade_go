package main

import (
	"flag"
	"fmt"
	"image/color"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	desktopapp "github.com/clipcascade/desktop/app"
	"github.com/clipcascade/desktop/config"
	"github.com/clipcascade/desktop/transfer"
	"github.com/clipcascade/pkg/constants"
)

var Version = "2.10"

// clipCascadeTheme provides a clean neutral-slate + cobalt-blue theme with zero extra memory overhead.
type clipCascadeTheme struct {
	base fyne.Theme
}

func (t clipCascadeTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	dark := variant == theme.VariantDark
	switch name {
	case theme.ColorNamePrimary:
		if dark {
			return color.NRGBA{R: 96, G: 165, B: 250, A: 255}
		}
		return color.NRGBA{R: 37, G: 99, B: 235, A: 255}
	case theme.ColorNameBackground:
		if dark {
			return color.NRGBA{R: 11, G: 16, B: 27, A: 255}
		}
		return color.NRGBA{R: 246, G: 248, B: 251, A: 255}
	case theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground:
		if dark {
			return color.NRGBA{R: 17, G: 24, B: 39, A: 255}
		}
		return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	case theme.ColorNameInputBackground:
		if dark {
			return color.NRGBA{R: 24, G: 34, B: 53, A: 255}
		}
		return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	case theme.ColorNameButton:
		if dark {
			return color.NRGBA{R: 30, G: 41, B: 59, A: 255}
		}
		return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	case theme.ColorNameInputBorder, theme.ColorNameSeparator:
		if dark {
			return color.NRGBA{R: 51, G: 65, B: 85, A: 255}
		}
		return color.NRGBA{R: 218, G: 224, B: 234, A: 255}
	case theme.ColorNameForeground:
		if dark {
			return color.NRGBA{R: 241, G: 245, B: 249, A: 255}
		}
		return color.NRGBA{R: 15, G: 23, B: 42, A: 255}
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
		if dark {
			return color.NRGBA{R: 148, G: 163, B: 184, A: 255}
		}
		return color.NRGBA{R: 100, G: 116, B: 139, A: 255}
	case theme.ColorNameSuccess:
		return color.NRGBA{R: 16, G: 185, B: 129, A: 255}
	case theme.ColorNameError:
		return color.NRGBA{R: 220, G: 38, B: 38, A: 255}
	}
	return t.base.Color(name, variant)
}

func (t clipCascadeTheme) Font(style fyne.TextStyle) fyne.Resource { return t.base.Font(style) }
func (t clipCascadeTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}
func (t clipCascadeTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 6
	case theme.SizeNameInnerPadding:
		return 10
	case theme.SizeNameInputRadius:
		return 8
	case theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameText:
		return 13.5
	}
	return t.base.Size(name)
}

func main() {
	serverURL := flag.String("server", "", "Server URL")
	username := flag.String("username", "", "Login username")
	password := flag.String("password", "", "Login password")
	noE2EE := flag.Bool("no-e2ee", false, "Disable end-to-end encryption")
	saveConfig := flag.Bool("save", false, "Save provided flags to config file")
	debugLog := flag.Bool("debug", false, "Enable debug logging")
	flag.Parse()

	level := slog.LevelInfo
	if *debugLog {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})))

	cfg := config.Load()
	if *serverURL != "" {
		cfg.ServerURL = config.NormalizeServerURL(*serverURL)
	}
	if *username != "" {
		cfg.Username = *username
	}
	if *password != "" {
		cfg.Password = *password
	}
	if *noE2EE {
		cfg.E2EEEnabled = false
	}
	if *saveConfig {
		if err := cfg.Save(); err != nil {
			slog.Error("failed to save config", "error", err)
			os.Exit(1)
		}
	}

	uiApp := fyneapp.NewWithID("com.clipcascade.desktopui")
	uiApp.Settings().SetTheme(clipCascadeTheme{base: theme.DefaultTheme()})
	w := uiApp.NewWindow("ClipCascade")
	w.Resize(fyne.NewSize(980, 680))

	client := desktopapp.NewWindowApplication(cfg)
	if err := client.Start(true); err != nil {
		dialog.ShowError(err, w)
	}

	var deferredFiles []transfer.DeferredFileRecord
	var selectedDeferredIdx = -1
	var allHistory []desktopapp.HistoryItem
	var visibleHistory []desktopapp.HistoryItem
	var selectedHistory *desktopapp.HistoryItem
	var transferItems []transfer.Task
	var searchQuery string
	var typeFilter = "全部"

	// Top Header Bar
	statusDot := canvas.NewCircle(color.NRGBA{R: 148, G: 163, B: 184, A: 255})
	dotWrap := container.NewCenter(container.NewGridWrap(fyne.NewSize(10, 10), statusDot))

	title := widget.NewLabelWithStyle("ClipCascade", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	e2eeBadge := widget.NewLabel(e2eeText(cfg.E2EEEnabled))
	e2eeBadge.Importance = widget.LowImportance
	statusValue := widget.NewLabelWithStyle("未连接", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	deviceCount := widget.NewLabel("· 在线 -")
	deviceCount.Importance = widget.LowImportance
	footerNote := widget.NewLabel("单击左侧预览，双击左侧直接复制回填（或点右上角「复制回填」）")
	footerNote.Importance = widget.LowImportance

	statusDetail := widget.NewLabel("尚未连接服务端")
	statusDetail.Wrapping = fyne.TextWrapWord
	statusTime := widget.NewLabel("更新时间：暂无")
	statusTime.Importance = widget.LowImportance
	lastEvent := widget.NewLabel("最近事件：暂无同步记录")
	lastEvent.Wrapping = fyne.TextWrapWord

	// Connection settings form controls
	serverEntry := widget.NewSelectEntry(nil)
	serverEntry.SetPlaceHolder("服务器地址，例如 http://192.168.1.8:5008")
	serverEntry.SetText(cfg.ServerURL)
	userEntry := widget.NewEntry()
	userEntry.SetPlaceHolder("用户名")
	userEntry.SetText(cfg.Username)
	passEntry := widget.NewPasswordEntry()
	passEntry.SetPlaceHolder("密码")
	passEntry.SetText(cfg.Password)
	e2eeCheck := widget.NewCheck("端到端加密 (E2EE)", nil)
	e2eeCheck.SetChecked(cfg.E2EEEnabled)
	p2pCheck := widget.NewCheck("P2P 加速通道", nil)
	p2pCheck.SetChecked(cfg.P2PEnabled)
	autoReconnectCheck := widget.NewCheck("断线自动重连", nil)
	autoReconnectCheck.SetChecked(cfg.AutoReconnect)
	stunEntry := widget.NewEntry()
	stunEntry.SetPlaceHolder(constants.DefaultStunURL)
	stunEntry.SetText(cfg.StunURL)

	saveCurrentConfig := func() error {
		err := client.SaveConfig(
			serverEntry.Text,
			userEntry.Text,
			passEntry.Text,
			e2eeCheck.Checked,
			p2pCheck.Checked,
			autoReconnectCheck.Checked,
			stunEntry.Text,
		)
		if err == nil {
			e2eeBadge.SetText(e2eeText(e2eeCheck.Checked))
		}
		return err
	}

	var filesList *widget.List
	refreshDeferred := func(showError bool) {
		go func() {
			items, err := client.ListDeferredFiles()
			fyne.Do(func() {
				if err != nil {
					if showError {
						dialog.ShowError(err, w)
					}
					return
				}
				deferredFiles = items
				if selectedDeferredIdx >= len(deferredFiles) {
					selectedDeferredIdx = -1
				}
				if filesList != nil {
					filesList.Refresh()
				}
			})
		}()
	}

	connectBtn := widget.NewButtonWithIcon("连接", theme.LoginIcon(), func() {
		if err := saveCurrentConfig(); err != nil {
			dialog.ShowError(err, w)
			return
		}
		go client.Connect()
	})
	connectBtn.Importance = widget.HighImportance
	disconnectBtn := widget.NewButtonWithIcon("断开", theme.LogoutIcon(), func() {
		go client.Disconnect()
	})
	webBtn := widget.NewButtonWithIcon("网页后台", theme.ComputerIcon(), func() {
		raw := strings.TrimSpace(serverEntry.Text)
		if raw == "" {
			dialog.ShowInformation("ClipCascade", "请先在「连接与设置」中填写服务端地址", w)
			return
		}
		parsed, err := url.Parse(raw)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		if err := uiApp.OpenURL(parsed); err != nil {
			dialog.ShowError(err, w)
		}
	})
	refreshBtn := widget.NewButtonWithIcon("刷新", theme.ViewRefreshIcon(), func() {
		go func() {
			if _, err := client.RefreshDeviceCounts(); err != nil {
				fyne.Do(func() { dialog.ShowError(err, w) })
			}
		}()
		refreshDeferred(true)
	})

	// Tab 1: Master-Detail Clipboard Workspace
	previewMeta := widget.NewLabelWithStyle("未选择记录", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	previewBody := widget.NewLabel("从左侧选择一条历史记录即可预览全文或图片。")
	previewBody.Wrapping = fyne.TextWrapWord
	previewTextScroll := container.NewVScroll(container.NewPadded(previewBody))
	previewImageHost := container.NewCenter()
	previewImageHost.Hide()

	var openImgBtn *widget.Button
	var copySelBtn *widget.Button

	renderDetail := func(item *desktopapp.HistoryItem) {
		selectedHistory = item
		if item == nil {
			previewMeta.SetText("未选择记录")
			previewBody.SetText("在任意设备复制文本、截图或文件后，这里会实时同步并支持一键回填。")
			previewTextScroll.Show()
			previewImageHost.Hide()
			copySelBtn.Disable()
			openImgBtn.Hide()
			return
		}
		copySelBtn.Enable()
		kind := "文本"
		if item.Type == constants.TypeImage {
			kind = "图片"
		} else if item.Type != constants.TypeText {
			kind = "文件"
		}
		extra := item.DisplaySize
		if extra == "" && item.Type == constants.TypeText {
			extra = fmt.Sprintf("%d 字", len([]rune(item.TextContent())))
		}
		previewMeta.SetText(fmt.Sprintf("%s · %s · %s · %s", directionLabel(item.Direction), kind, item.CreatedAt.Format("15:04:05"), extra))

		if item.Type == constants.TypeImage && item.ImagePath != "" {
			if _, err := os.Stat(item.ImagePath); err == nil {
				img := canvas.NewImageFromFile(item.ImagePath)
				img.FillMode = canvas.ImageFillContain
				img.SetMinSize(fyne.NewSize(420, 320))
				previewImageHost.Objects = []fyne.CanvasObject{img}
				previewImageHost.Refresh()
				previewImageHost.Show()
				previewTextScroll.Hide()
				openImgBtn.Show()
				return
			}
		}
		openImgBtn.Hide()
		previewImageHost.Hide()
		previewTextScroll.Show()
		text := item.TextContent()
		if item.Type != constants.TypeText {
			text = fmt.Sprintf("文件名：%s\n大小：%s", item.FileName, item.DisplaySize)
		}
		if len([]rune(text)) > 8000 {
			text = string([]rune(text)[:8000]) + "\n…"
		}
		previewBody.SetText(text)
	}

	copySelBtn = widget.NewButtonWithIcon("复制回填", theme.ContentCopyIcon(), func() {
		if selectedHistory == nil {
			return
		}
		if err := client.CopyHistory(selectedHistory.ID); err != nil {
			dialog.ShowError(err, w)
			return
		}
		footerNote.SetText("✓ 已回填到系统剪贴板 · " + time.Now().Format("15:04:05"))
	})
	copySelBtn.Importance = widget.HighImportance
	copySelBtn.Disable()

	openImgBtn = widget.NewButtonWithIcon("放大查看", theme.ZoomInIcon(), func() {
		if selectedHistory != nil && selectedHistory.ImagePath != "" {
			showImagePreview(w, selectedHistory.ImagePath)
		}
	})
	openImgBtn.Hide()

	applyHistoryFilter := func() {
		q := strings.ToLower(strings.TrimSpace(searchQuery))
		filtered := make([]desktopapp.HistoryItem, 0, len(allHistory))
		for _, item := range allHistory {
			switch typeFilter {
			case "文本":
				if item.Type != constants.TypeText {
					continue
				}
			case "图片":
				if item.Type != constants.TypeImage {
					continue
				}
			case "文件":
				if item.Type == constants.TypeText || item.Type == constants.TypeImage {
					continue
				}
			}
			if q != "" && !strings.Contains(strings.ToLower(item.TextContent()), q) &&
				!strings.Contains(strings.ToLower(item.FileName), q) {
				continue
			}
			filtered = append(filtered, item)
		}
		visibleHistory = filtered
		if len(visibleHistory) > 0 {
			itemCopy := visibleHistory[0]
			renderDetail(&itemCopy)
		} else {
			renderDetail(nil)
		}
	}

	copyHistoryItem := func(id widget.ListItemID) {
		if id < 0 || id >= len(visibleHistory) {
			return
		}
		item := visibleHistory[id]
		if err := client.CopyHistory(item.ID); err != nil {
			dialog.ShowError(err, w)
			return
		}
		footerNote.SetText("✓ 已复制到系统剪贴板 · " + time.Now().Format("15:04:05"))
	}

	var historyList *widget.List
	var lastTapItemID string
	var lastTapAt time.Time

	historyList = widget.NewList(
		func() int { return len(visibleHistory) },
		func() fyne.CanvasObject {
			icon := widget.NewIcon(theme.ContentCopyIcon())
			titleTxt := canvas.NewText("内容", theme.Color(theme.ColorNameForeground))
			titleTxt.TextSize = 13.5
			titleTxt.TextStyle = fyne.TextStyle{Bold: true}
			metaTxt := canvas.NewText("方向 · 时间", theme.Color(theme.ColorNamePlaceHolder))
			metaTxt.TextSize = 11.5
			textStack := container.New(layout.NewCustomPaddedVBoxLayout(3), titleTxt, metaTxt)
			content := container.New(
				layout.NewCustomPaddedLayout(6, 6, 10, 10),
				container.NewBorder(nil, nil, container.NewCenter(icon), nil, textStack),
			)
			return newHistoryRowWidget(content, func(id widget.ListItemID) {
				if id < 0 || id >= len(visibleHistory) {
					return
				}
				historyList.Select(id)
				itemID := visibleHistory[id].ID
				now := time.Now()
				if itemID != "" && itemID == lastTapItemID && now.Sub(lastTapAt) <= 450*time.Millisecond {
					lastTapItemID = ""
					copyHistoryItem(id)
					return
				}
				lastTapItemID = itemID
				lastTapAt = now
			})
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(visibleHistory) {
				return
			}
			rowWidget := obj.(*historyRowWidget)
			rowWidget.id = id
			padded := rowWidget.content.(*fyne.Container)
			row := padded.Objects[0].(*fyne.Container)
			textStack := row.Objects[0].(*fyne.Container)
			iconWrap := row.Objects[1].(*fyne.Container)
			icon := iconWrap.Objects[0].(*widget.Icon)
			titleTxt := textStack.Objects[0].(*canvas.Text)
			metaTxt := textStack.Objects[1].(*canvas.Text)

			item := visibleHistory[id]
			icon.SetResource(historyIcon(item.Type))
			titleTxt.Text = truncateSingleLine(historyBody(item), 34)
			titleTxt.Color = uiApp.Settings().Theme().Color(theme.ColorNameForeground, uiApp.Settings().ThemeVariant())
			titleTxt.Refresh()
			metaTxt.Text = fmt.Sprintf("%s · %s", directionLabel(item.Direction), item.CreatedAt.Format("15:04:05"))
			metaTxt.Color = uiApp.Settings().Theme().Color(theme.ColorNamePlaceHolder, uiApp.Settings().ThemeVariant())
			metaTxt.Refresh()
		},
	)
	historyList.OnSelected = func(id widget.ListItemID) {
		if id < 0 || id >= len(visibleHistory) {
			return
		}
		item := visibleHistory[id]
		renderDetail(&item)
	}

	searchEntry := widget.NewEntry()
	searchEntry.SetPlaceHolder("搜索文本、文件名…")
	searchEntry.OnChanged = func(s string) {
		searchQuery = s
		applyHistoryFilter()
		historyList.Refresh()
	}

	typeSelect := widget.NewSelect([]string{"全部", "文本", "图片", "文件"}, func(v string) {
		typeFilter = v
		applyHistoryFilter()
		historyList.Refresh()
	})
	typeSelect.SetSelected("全部")

	clearHistoryBtn := widget.NewButtonWithIcon("清空", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("清空历史", "确认清空本机所有剪贴板历史记录吗？", func(ok bool) {
			if !ok {
				return
			}
			if err := client.ClearHistory(); err != nil {
				dialog.ShowError(err, w)
				return
			}
			footerNote.SetText("已清空本地剪贴板历史")
		}, w)
	})

	leftTop := container.NewVBox(
		container.NewBorder(nil, nil, nil, typeSelect, searchEntry),
	)
	leftPane := container.NewBorder(container.NewPadded(leftTop), nil, nil, nil, historyList)

	detailHeader := container.NewPadded(container.NewHBox(
		previewMeta,
		layoutSpacer(),
		openImgBtn,
		copySelBtn,
		clearHistoryBtn,
	))
	rightPane := container.NewBorder(
		container.NewVBox(detailHeader, widget.NewSeparator()),
		nil, nil, nil,
		container.NewStack(previewTextScroll, previewImageHost),
	)

	historySplit := container.NewHSplit(leftPane, rightPane)
	historySplit.SetOffset(0.42)
	historyPane := container.NewBorder(nil, container.NewPadded(footerNote), nil, nil, historySplit)

	// Tab 2: Deferred Large Files + Active Transfers
	actionFileBtn := widget.NewButtonWithIcon("请求 / 下载选中文件", theme.DownloadIcon(), func() {
		if selectedDeferredIdx < 0 || selectedDeferredIdx >= len(deferredFiles) {
			return
		}
		item := deferredFiles[selectedDeferredIdx]
		go func() {
			if item.Status == "ready" && item.RelayID != "" {
				path, err := client.DownloadDeferredFile(item)
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, w)
						return
					}
					dialog.ShowInformation("ClipCascade", "文件已下载并写入系统文件剪贴板：\n"+path, w)
				})
				return
			}
			_, active, err := client.RequestDeferredFile(item.DeferredID)
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				footerNote.SetText(fmt.Sprintf("已请求源设备上传（在线源设备：%d）", active))
				refreshDeferred(false)
			})
		}()
	})
	actionFileBtn.Importance = widget.HighImportance
	actionFileBtn.Disable()

	filesList = widget.NewList(
		func() int { return len(deferredFiles) },
		func() fyne.CanvasObject {
			icon := widget.NewIcon(theme.FileIcon())
			nameTxt := canvas.NewText("文件", theme.Color(theme.ColorNameForeground))
			nameTxt.TextSize = 13.5
			nameTxt.TextStyle = fyne.TextStyle{Bold: true}
			metaTxt := canvas.NewText("状态", theme.Color(theme.ColorNamePlaceHolder))
			metaTxt.TextSize = 11.5
			textStack := container.New(layout.NewCustomPaddedVBoxLayout(3), nameTxt, metaTxt)
			return container.New(
				layout.NewCustomPaddedLayout(6, 6, 10, 10),
				container.NewBorder(nil, nil, container.NewCenter(icon), nil, textStack),
			)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(deferredFiles) {
				return
			}
			padded := obj.(*fyne.Container)
			row := padded.Objects[0].(*fyne.Container)
			textStack := row.Objects[0].(*fyne.Container)
			nameTxt := textStack.Objects[0].(*canvas.Text)
			metaTxt := textStack.Objects[1].(*canvas.Text)
			item := deferredFiles[id]
			nameTxt.Text = truncateSingleLine(item.FileName, 44)
			nameTxt.Color = uiApp.Settings().Theme().Color(theme.ColorNameForeground, uiApp.Settings().ThemeVariant())
			nameTxt.Refresh()
			metaTxt.Text = fmt.Sprintf("%s · %s", deferredStatus(item), item.FileSizeHuman)
			metaTxt.Color = uiApp.Settings().Theme().Color(theme.ColorNamePlaceHolder, uiApp.Settings().ThemeVariant())
			metaTxt.Refresh()
		},
	)
	filesList.OnSelected = func(id widget.ListItemID) {
		if id < 0 || id >= len(deferredFiles) {
			selectedDeferredIdx = -1
			actionFileBtn.Disable()
			return
		}
		selectedDeferredIdx = id
		item := deferredFiles[id]
		if item.Status == "ready" && item.RelayID != "" {
			actionFileBtn.SetText("下载到本地并写入剪贴板")
		} else {
			actionFileBtn.SetText("向源设备请求上传")
		}
		actionFileBtn.Enable()
	}

	transfersList := widget.NewList(
		func() int { return len(transferItems) },
		func() fyne.CanvasObject {
			label := widget.NewLabel("任务")
			bar := widget.NewProgressBar()
			return container.NewPadded(container.NewVBox(label, bar))
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(transferItems) {
				return
			}
			padded := obj.(*fyne.Container)
			box := padded.Objects[0].(*fyne.Container)
			label := box.Objects[0].(*widget.Label)
			bar := box.Objects[1].(*widget.ProgressBar)
			task := transferItems[id]
			label.SetText(fmt.Sprintf("%s · %s · %s", task.Direction, task.Status, task.FileName))
			if task.TotalBytes > 0 {
				bar.SetValue(float64(task.DoneBytes) / float64(task.TotalBytes))
			} else {
				bar.SetValue(0)
			}
		},
	)

	filesHeader := container.NewHBox(
		widget.NewLabelWithStyle("大文件按需队列", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		layoutSpacer(),
		actionFileBtn,
		widget.NewButtonWithIcon("刷新", theme.ViewRefreshIcon(), func() { refreshDeferred(true) }),
	)
	transfersHeader := widget.NewLabelWithStyle("实时传输进度", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	filesAndTransfers := container.NewVSplit(
		container.NewBorder(container.NewPadded(filesHeader), nil, nil, nil, filesList),
		container.NewBorder(container.NewPadded(transfersHeader), nil, nil, nil, transfersList),
	)
	filesAndTransfers.SetOffset(0.62)

	// Tab 3: Connection & Diagnostics
	discoverBtn := widget.NewButtonWithIcon("发现", theme.SearchIcon(), func() {
		go func() {
			urls, err := client.DiscoverServers()
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				sort.Strings(urls)
				serverEntry.SetOptions(urls)
				if strings.TrimSpace(serverEntry.Text) == "" && len(urls) > 0 {
					serverEntry.SetText(urls[0])
				}
			})
		}()
	})
	saveBtn := widget.NewButtonWithIcon("保存配置", theme.DocumentSaveIcon(), func() {
		if err := saveCurrentConfig(); err != nil {
			dialog.ShowError(err, w)
			return
		}
		footerNote.SetText("✓ 配置已保存")
	})
	saveBtn.Importance = widget.HighImportance
	reconnectBtn := widget.NewButtonWithIcon("保存并重连", theme.ViewRefreshIcon(), func() {
		if err := saveCurrentConfig(); err != nil {
			dialog.ShowError(err, w)
			return
		}
		go func() {
			client.Disconnect()
			time.Sleep(300 * time.Millisecond)
			client.Connect()
		}()
	})

	settingsForm := widget.NewCard("服务端与账号", "填写 ClipCascade 服务端地址，或点右侧自动发现局域网节点", container.NewVBox(
		container.NewBorder(nil, nil, nil, discoverBtn, serverEntry),
		container.NewGridWithColumns(2, userEntry, passEntry),
		container.NewGridWithColumns(3, e2eeCheck, p2pCheck, autoReconnectCheck),
		stunEntry,
		container.NewHBox(saveBtn, reconnectBtn),
	))
	diagnosticsCard := widget.NewCard("运行状态与本地路径", "", container.NewVBox(
		statusDetail,
		statusTime,
		lastEvent,
		widget.NewSeparator(),
		widget.NewLabel("配置文件："+cfg.FilePath),
		widget.NewLabel("临时目录："+filepath.Join(os.TempDir(), "ClipCascade")),
	))
	settingsPane := container.NewVScroll(container.NewPadded(container.NewVBox(settingsForm, diagnosticsCard)))

	tabs := container.NewAppTabs(
		container.NewTabItemWithIcon("剪贴板", theme.ContentCopyIcon(), historyPane),
		container.NewTabItemWithIcon("大文件与传输", theme.FileIcon(), filesAndTransfers),
		container.NewTabItemWithIcon("连接与设置", theme.SettingsIcon(), settingsPane),
	)
	tabs.SetTabLocation(container.TabLocationTop)

	if strings.TrimSpace(cfg.ServerURL) == "" || strings.TrimSpace(cfg.Username) == "" {
		tabs.SelectIndex(2)
	}

	headerBar := container.NewPadded(container.NewBorder(
		nil, widget.NewSeparator(), nil, nil,
		container.NewHBox(
			title,
			e2eeBadge,
			widget.NewSeparator(),
			dotWrap,
			statusValue,
			deviceCount,
			layoutSpacer(),
			webBtn,
			connectBtn,
			disconnectBtn,
			refreshBtn,
		),
	))

	w.SetContent(container.NewBorder(headerBar, nil, nil, nil, tabs))

	updateTrayStatus := installTray(uiApp, w, client)
	w.SetCloseIntercept(func() { w.Hide() })

	stop := make(chan struct{})
	go func() {
		deviceTicker := time.NewTicker(5 * time.Second)
		refreshTicker := time.NewTicker(800 * time.Millisecond)
		deferredTicker := time.NewTicker(8 * time.Second)
		defer deviceTicker.Stop()
		defer refreshTicker.Stop()
		defer deferredTicker.Stop()
		refreshDeferred(false)

		var lastHistoryKey string
		var lastTransferCount = -1
		for {
			select {
			case <-stop:
				return
			case <-deviceTicker.C:
				_, _ = client.RefreshDeviceCounts()
			case <-deferredTicker.C:
				refreshDeferred(false)
			case <-refreshTicker.C:
				snap := client.Snapshot()
				fyne.Do(func() {
					updateTrayStatus(snap.Status)
					statusValue.SetText(statusLabel(snap.Status))
					statusDot.FillColor = statusColor(snap.Status)
					statusDot.Refresh()
					statusDetail.SetText(snap.StatusDetail)
					if !snap.StatusAt.IsZero() {
						statusTime.SetText("更新时间：" + snap.StatusAt.Format("15:04:05"))
					}
					if !snap.Devices.UpdatedAt.IsZero() {
						deviceCount.SetText(fmt.Sprintf("· %d 台在线（同步 %d 台）", snap.Devices.OnlineDevices, snap.Devices.SyncTargets))
					}
					lastEvent.SetText(snap.LastEvent)

					hKey := historyFingerprint(snap.History)
					if hKey != lastHistoryKey {
						lastHistoryKey = hKey
						allHistory = snap.History
						applyHistoryFilter()
						historyList.Refresh()
					}
					if len(snap.Transfers) != lastTransferCount || len(snap.Transfers) > 0 {
						lastTransferCount = len(snap.Transfers)
						transferItems = snap.Transfers
						transfersList.Refresh()
					}
					if snap.Connected {
						connectBtn.Disable()
						disconnectBtn.Enable()
					} else {
						connectBtn.Enable()
						disconnectBtn.Disable()
					}
				})
			}
		}
	}()

	w.ShowAndRun()
	close(stop)
	client.Shutdown()
}

func e2eeText(enabled bool) string {
	if enabled {
		return fmt.Sprintf("v%s · E2EE", Version)
	}
	return fmt.Sprintf("v%s · 明文", Version)
}

func historyFingerprint(items []desktopapp.HistoryItem) string {
	if len(items) == 0 {
		return "0"
	}
	return fmt.Sprintf("%d:%s:%d", len(items), items[0].ID, items[0].CreatedAt.UnixNano())
}

func statusColor(status string) color.Color {
	switch status {
	case "Connected ✓":
		return color.NRGBA{R: 16, G: 185, B: 129, A: 255}
	case "Connecting...", "Reconnecting...":
		return color.NRGBA{R: 245, G: 158, B: 11, A: 255}
	case "Login Failed":
		return color.NRGBA{R: 220, G: 38, B: 38, A: 255}
	default:
		return color.NRGBA{R: 148, G: 163, B: 184, A: 255}
	}
}

func installTray(a fyne.App, w fyne.Window, client *desktopapp.Application) func(string) {
	desk, ok := a.(desktop.App)
	if !ok {
		return func(string) {}
	}
	desk.SetSystemTrayWindow(w)
	desk.SetSystemTrayIcon(theme.ComputerIcon())
	desk.SetSystemTrayMenu(fyne.NewMenu("ClipCascade",
		fyne.NewMenuItem("显示窗口", func() { w.Show() }),
		fyne.NewMenuItem("连接", func() { go client.Connect() }),
		fyne.NewMenuItem("断开", func() { go client.Disconnect() }),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("退出", func() {
			client.Shutdown()
			a.Quit()
		}),
	))
	return attachNativeHistory(a, client)
}

func layoutSpacer() fyne.CanvasObject {
	return layout.NewSpacer()
}

func historyIcon(t string) fyne.Resource {
	switch t {
	case constants.TypeImage:
		return theme.MediaPhotoIcon()
	case constants.TypeFileEager, constants.TypeFileStub, constants.TypeFileOffer, constants.TypeFiles:
		return theme.FileIcon()
	default:
		return theme.ContentCopyIcon()
	}
}

func historyBody(item desktopapp.HistoryItem) string {
	if item.DisplaySize != "" {
		return fmt.Sprintf("%s · %s", item.Text, item.DisplaySize)
	}
	return item.Text
}

func truncateSingleLine(raw string, maxRunes int) string {
	clean := strings.Join(strings.Fields(strings.ReplaceAll(raw, "\x00", "")), " ")
	if clean == "" {
		return "(空白文本)"
	}
	runes := []rune(clean)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return clean
}

// historyRowWidget preserves instant single-click selection while enabling double-click copy
// without introducing Fyne's built-in DoubleTapDelay lag on single clicks.
type historyRowWidget struct {
	widget.BaseWidget
	id      widget.ListItemID
	content fyne.CanvasObject
	onTap   func(widget.ListItemID)
}

func newHistoryRowWidget(content fyne.CanvasObject, onTap func(widget.ListItemID)) *historyRowWidget {
	r := &historyRowWidget{
		id:      -1,
		content: content,
		onTap:   onTap,
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *historyRowWidget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}

func (r *historyRowWidget) Tapped(*fyne.PointEvent) {
	if r.onTap != nil && r.id >= 0 {
		r.onTap(r.id)
	}
}

func directionLabel(direction string) string {
	switch direction {
	case "sent":
		return "↑ 发送"
	case "local":
		return "· 本机"
	default:
		return "↓ 接收"
	}
}

func deferredStatus(item transfer.DeferredFileRecord) string {
	switch item.Status {
	case "pending":
		return "待请求"
	case "requested":
		return "已请求"
	case "uploading":
		if item.UploadPercent > 0 {
			return fmt.Sprintf("上传中 %d%%", item.UploadPercent)
		}
		return "上传中"
	case "ready":
		return "可下载"
	case "failed":
		if item.LastError != "" {
			return "失败：" + item.LastError
		}
		return "失败"
	default:
		return item.Status
	}
}

func statusLabel(status string) string {
	switch status {
	case "Connected ✓":
		return "已连接"
	case "Connecting...":
		return "连接中"
	case "Reconnecting...":
		return "重连中"
	case "Login Failed":
		return "连接失败"
	case "Disconnected":
		return "未连接"
	default:
		if strings.TrimSpace(status) == "" {
			return "未连接"
		}
		return status
	}
}

func showImagePreview(w fyne.Window, path string) {
	if _, err := os.Stat(path); err != nil {
		dialog.ShowError(fmt.Errorf("图片文件不存在：%s", path), w)
		return
	}
	img := canvas.NewImageFromFile(path)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(720, 520))
	dialog.ShowCustom("图片预览", "关闭", img, w)
}
