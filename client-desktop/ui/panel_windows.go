//go:build windows

package ui

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/clipcascade/desktop/traymodel"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/sys/windows"
)

const (
	wmActivate      = 0x0006
	wmClose         = 0x0010
	wmSetFont       = 0x0030
	wmKeyDown       = 0x0100
	wmCommand       = 0x0111
	wmMouseMove     = 0x0200
	wmLeftBtnDown   = 0x0201
	wmLeftButtonUp  = 0x0202
	wmAppStatus     = 0x8001
	wmAppCopied     = 0x8002
	wmAppImage      = 0x8003
	wmAppThumbReady = 0x8004
	wmAppReloaded   = 0x8005

	lbAddString     = 0x0180
	lbResetContent  = 0x0184
	lbSetCurrent    = 0x0186
	lbGetCurrent    = 0x0188
	lbGetTopIndex   = 0x018e
	lbSetTopIndex   = 0x0197
	lbSetItemHeight = 0x01a0
	lbGetItemHeight = 0x01a1
	lbItemFromPoint = 0x01a9
	emSetMargins    = 0x00d3

	searchID        = 101
	listID          = 102
	tabAllID        = 110
	tabTextID       = 111
	tabImageID      = 112
	tabFileID       = 113
	contextActionID = 114
	connToggleID    = 115
	moreMenuID      = 116
	previewEditID   = 117

	menuOpenWebID = 201
	menuClearID   = 202
	menuQuitID    = 203

	editChanged = 0x0300

	panelBaseWidth  = 790
	panelBaseHeight = 512
	headerBaseH     = 52
	footerBaseH     = 40
	leftBaseW       = 334
	rowBaseH        = 50
	maxVisibleItems = 50
	maxThumbCache   = 48
)

var (
	winUser32  = windows.NewLazySystemDLL("user32.dll")
	winGdi32   = windows.NewLazySystemDLL("gdi32.dll")
	winKernel  = windows.NewLazySystemDLL("kernel32.dll")
	winShell32 = windows.NewLazySystemDLL("shell32.dll")

	registerClass                 = winUser32.NewProc("RegisterClassExW")
	createWindow                  = winUser32.NewProc("CreateWindowExW")
	destroyWindow                 = winUser32.NewProc("DestroyWindow")
	defaultWindowProc             = winUser32.NewProc("DefWindowProcW")
	callWindowProc                = winUser32.NewProc("CallWindowProcW")
	setWindowLongPtr              = winUser32.NewProc("SetWindowLongPtrW")
	sendMessage                   = winUser32.NewProc("SendMessageW")
	postMessage                   = winUser32.NewProc("PostMessageW")
	showWindow                    = winUser32.NewProc("ShowWindow")
	isWindowVisible               = winUser32.NewProc("IsWindowVisible")
	setWindowText                 = winUser32.NewProc("SetWindowTextW")
	getWindowText                 = winUser32.NewProc("GetWindowTextW")
	getWindowTextLength           = winUser32.NewProc("GetWindowTextLengthW")
	setForegroundWindow           = winUser32.NewProc("SetForegroundWindow")
	getForegroundWindow           = winUser32.NewProc("GetForegroundWindow")
	setFocus                      = winUser32.NewProc("SetFocus")
	enableWindow                  = winUser32.NewProc("EnableWindow")
	getCursorPos                  = winUser32.NewProc("GetCursorPos")
	monitorFromPoint              = winUser32.NewProc("MonitorFromPoint")
	getMonitorInfo                = winUser32.NewProc("GetMonitorInfoW")
	setWindowPos                  = winUser32.NewProc("SetWindowPos")
	moveWindow                    = winUser32.NewProc("MoveWindow")
	getWindowRect                 = winUser32.NewProc("GetWindowRect")
	loadCursor                    = winUser32.NewProc("LoadCursorW")
	getKeyState                   = winUser32.NewProc("GetKeyState")
	getDpiForWindow               = winUser32.NewProc("GetDpiForWindow")
	setProcessDpiAwarenessContext = winUser32.NewProc("SetProcessDpiAwarenessContext")
	createPopupMenu               = winUser32.NewProc("CreatePopupMenu")
	appendMenu                    = winUser32.NewProc("AppendMenuW")
	trackPopupMenu                = winUser32.NewProc("TrackPopupMenu")
	destroyMenu                   = winUser32.NewProc("DestroyMenu")

	getModuleHandle  = winKernel.NewProc("GetModuleHandleW")
	getStockObject   = winGdi32.NewProc("GetStockObject")
	createFont       = winGdi32.NewProc("CreateFontW")
	createDIBSection = winGdi32.NewProc("CreateDIBSection")
	deleteObject     = winGdi32.NewProc("DeleteObject")
	shellExecute     = winShell32.NewProc("ShellExecuteW")

	dpiInitOnce      sync.Once
	activeTray       *Tray
	currentPanel     *windowsHistoryPanel
	currentPanelHwnd atomic.Uintptr
	panelWindowProc  = windows.NewCallback(historyWindowProc)
	panelSearchProc  = windows.NewCallback(historySearchProc)
	panelListProc    = windows.NewCallback(historyListProc)
	panelButtonProc  = windows.NewCallback(historyButtonProc)
)

type windowClass struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background windows.Handle
	MenuName, ClassName                *uint16
	SmallIcon                          windows.Handle
}

type screenPoint struct{ X, Y int32 }
type screenRect struct{ Left, Top, Right, Bottom int32 }
type monitorInfo struct {
	Size    uint32
	Monitor screenRect
	Work    screenRect
	Flags   uint32
}

type bitmapInfoHeader struct {
	Size          uint32
	Width, Height int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors uint32
}

type imageResult struct {
	generation uint64
	bitmap     uintptr
	width      int
	height     int
	origW      int
	origH      int
	err        error
}

type thumbEntry struct {
	bitmap uintptr
	size   int
}

type windowsHistoryPanel struct {
	tray *Tray
	hwnd uintptr

	// Child controls
	search        uintptr
	list          uintptr
	preview       uintptr
	tabButtons    [4]uintptr
	contextButton uintptr
	connButton    uintptr
	moreButton    uintptr

	previousWindow uintptr
	oldSearchProc  uintptr
	oldListProc    uintptr
	oldButtonProcs map[uintptr]uintptr
	hoverButton    uintptr

	dpi        uint32
	appearance windowsPanelAppearance

	// Data & selection state
	all          []traymodel.HistoryItem
	visible      []traymodel.HistoryItem
	selectedTab  int
	selectedRow  int
	selectedKind ItemVisualKind
	previewTitle string
	previewMeta  string
	previewError string
	contextPath  string
	contextURL   string
	contextLabel string
	statusText   string
	isConnected  bool
	isBusy       bool
	menuOpen     bool

	// Preview image & async thumbnail cache (strictly bounded & released on destroy)
	mu                sync.Mutex
	previewGeneration uint64
	pendingImage      imageResult
	activeImageBitmap uintptr
	activeImageW      int
	activeImageH      int
	imageDimCaption   string
	imageLoading      bool
	imageError        string
	copyError         error

	thumbMu      sync.Mutex
	thumbCache   map[string]thumbEntry
	thumbOrder   []string
	thumbLoading map[string]bool
	thumbPending map[string]thumbEntry
}

func setActiveTray(tray *Tray) { activeTray = tray }

func initWindowsDPIAwareness() {
	dpiInitOnce.Do(func() {
		if setProcessDpiAwarenessContext.Find() == nil {
			// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
			setProcessDpiAwarenessContext.Call(^uintptr(3))
		}
	})
}

func (p *windowsHistoryPanel) s(dip int) int {
	return ScaleDIP(dip, p.dpi)
}

func (p *windowsHistoryPanel) windowDPI() uint32 {
	if p.hwnd != 0 && getDpiForWindow.Find() == nil {
		if d, _, _ := getDpiForWindow.Call(p.hwnd); d >= 96 && d <= 480 {
			return uint32(d)
		}
	}
	return 96
}

// showHistory is called on the native tray's message-loop thread.
func (t *Tray) showHistory() {
	initWindowsDPIAwareness()
	if currentPanel == nil {
		panel, err := newWindowsHistoryPanel(t)
		if err != nil {
			slog.Error("无法打开托盘历史面板", "error", err)
			return
		}
		currentPanel = panel
		currentPanelHwnd.Store(panel.hwnd)
	}
	p := currentPanel
	if visible, _, _ := isWindowVisible.Call(p.hwnd); visible != 0 {
		p.hide()
		return
	}
	p.previousWindow, _, _ = getForegroundWindow.Call()
	p.hoverButton = 0
	p.selectedTab = 0
	p.all = t.items()
	p.position()
	if p.syncDPIAndAppearance(false) {
		p.position()
	}
	for _, btn := range p.tabButtons {
		invalidateRect.Call(btn, 0, 0)
	}
	setText(p.search, "")
	p.filter("")
	p.refreshStatus()
	showWindow.Call(p.hwnd, 1)
	setForegroundWindow.Call(p.hwnd)
	setFocus.Call(p.search)
}

func updatePanelStatus(string) {
	if hwnd := currentPanelHwnd.Load(); hwnd != 0 {
		postMessage.Call(hwnd, wmAppStatus, 0, 0)
	}
}

func newWindowsHistoryPanel(tray *Tray) (*windowsHistoryPanel, error) {
	const (
		wsPopup        = 0x80000000
		wsChild        = 0x40000000
		wsClipChildren = 0x02000000
		wsVisible      = 0x10000000
		wsTabStop      = 0x00010000
		wsVScroll      = 0x00200000
		wsExTool       = 0x00000080
		wsExTopmost    = 0x00000008
		esAutoHScroll  = 0x0080
		esMultiline    = 0x0004
		esAutoVScroll  = 0x0040
		esReadOnly     = 0x0800
		lbsNotify      = 0x0001
		lbsOwnerDraw   = 0x0010
		lbsHasStrings  = 0x0040
		lbsNoIntegral  = 0x0100
		bsOwnerDraw    = 0x000b
	)

	instance, _, _ := getModuleHandle.Call(0)
	cursor, _, _ := loadCursor.Call(0, 32512)
	className, _ := windows.UTF16PtrFromString("ClipCascadeHistoryPanelV2")
	class := windowClass{
		Size:      uint32(unsafe.Sizeof(windowClass{})),
		Style:     0x00020000, // CS_DROPSHADOW
		WndProc:   panelWindowProc,
		Instance:  windows.Handle(instance),
		Cursor:    windows.Handle(cursor),
		ClassName: className,
	}
	if result, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); result == 0 && err != windows.ERROR_CLASS_ALREADY_EXISTS {
		return nil, fmt.Errorf("register history panel: %w", err)
	}

	panel := &windowsHistoryPanel{
		tray:           tray,
		dpi:            96,
		selectedRow:    -1,
		oldButtonProcs: make(map[uintptr]uintptr),
		thumbCache:     make(map[string]thumbEntry),
		thumbLoading:   make(map[string]bool),
		thumbPending:   make(map[string]thumbEntry),
	}
	panel.appearance = newWindowsPanelAppearance(panel.dpi)
	currentPanel = panel

	panel.hwnd = createNativeWindow(
		wsExTool|wsExTopmost, "ClipCascadeHistoryPanelV2", "ClipCascade",
		wsPopup|wsClipChildren, 0, 0, panelBaseWidth, panelBaseHeight, 0, 0, instance,
	)
	if panel.hwnd == 0 {
		panel.appearance.release()
		currentPanel = nil
		return nil, fmt.Errorf("create history panel")
	}

	panel.dpi = panel.windowDPI()
	if panel.dpi != 96 {
		panel.appearance.release()
		panel.appearance = newWindowsPanelAppearance(panel.dpi)
	}

	child := func(class, title string, style uint32, id int) uintptr {
		return createNativeWindow(0, class, title, wsChild|wsVisible|style, 0, 0, 10, 10, panel.hwnd, uintptr(id), instance)
	}

	panel.search = child("EDIT", "", wsTabStop|esAutoHScroll, searchID)
	panel.list = child("LISTBOX", "", wsTabStop|wsVScroll|lbsNotify|lbsOwnerDraw|lbsHasStrings|lbsNoIntegral, listID)
	panel.preview = child("EDIT", "", wsVScroll|esMultiline|esAutoVScroll|esReadOnly, previewEditID)

	tabTitles := [4]string{"全部", "文本", "图片", "文件"}
	tabIDs := [4]int{tabAllID, tabTextID, tabImageID, tabFileID}
	for i := 0; i < 4; i++ {
		panel.tabButtons[i] = child("BUTTON", tabTitles[i], wsTabStop|bsOwnerDraw, tabIDs[i])
	}
	panel.contextButton = child("BUTTON", "打开原图", wsTabStop|bsOwnerDraw, contextActionID)
	panel.connButton = child("BUTTON", "立即连接", wsTabStop|bsOwnerDraw, connToggleID)
	panel.moreButton = child("BUTTON", "更多 ▾", wsTabStop|bsOwnerDraw, moreMenuID)

	for _, ctrl := range []uintptr{
		panel.search, panel.list, panel.preview,
		panel.tabButtons[0], panel.tabButtons[1], panel.tabButtons[2], panel.tabButtons[3],
		panel.contextButton, panel.connButton, panel.moreButton,
	} {
		if ctrl == 0 {
			destroyWindow.Call(panel.hwnd)
			currentPanel = nil
			return nil, fmt.Errorf("create history panel controls")
		}
	}

	showWindow.Call(panel.contextButton, 0)
	panel.applyWindowChrome()
	panel.layoutControls()
	panel.applyFonts()

	placeholder, _ := windows.UTF16PtrFromString("搜索历史记录…")
	sendMessage.Call(panel.search, 0x1501, 1, uintptr(unsafe.Pointer(placeholder))) // EM_SETCUEBANNER

	panel.oldSearchProc, _, _ = setWindowLongPtr.Call(panel.search, ^uintptr(3), panelSearchProc)
	panel.oldListProc, _, _ = setWindowLongPtr.Call(panel.list, ^uintptr(3), panelListProc)
	for _, btn := range panel.allButtons() {
		old, _, _ := setWindowLongPtr.Call(btn, ^uintptr(3), panelButtonProc)
		panel.oldButtonProcs[btn] = old
	}
	return panel, nil
}

func (p *windowsHistoryPanel) allButtons() []uintptr {
	return []uintptr{
		p.tabButtons[0], p.tabButtons[1], p.tabButtons[2], p.tabButtons[3],
		p.contextButton, p.connButton, p.moreButton,
	}
}

func (p *windowsHistoryPanel) layoutControls() {
	w := p.s(panelBaseWidth)
	h := p.s(panelBaseHeight)
	headerH := p.s(headerBaseH)
	footerH := p.s(footerBaseH)
	leftW := p.s(leftBaseW)
	bodyH := h - headerH - footerH

	setWindowPos.Call(p.hwnd, 0, 0, 0, uintptr(w), uintptr(h), 0x0002|0x0004|0x0010) // SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE

	// Search input inside rounded search pill (14..322, 10..42)
	moveWindow.Call(p.search, uintptr(p.s(40)), uintptr(p.s(17)), uintptr(p.s(272)), uintptr(p.s(19)), 1)

	// Segmented type filter tabs inside pill track (348..588, 11..41)
	tabStart := p.s(350)
	tabW := p.s(59)
	tabH := p.s(26)
	tabY := p.s(13)
	for i := 0; i < 4; i++ {
		moveWindow.Call(p.tabButtons[i], uintptr(tabStart+i*tabW), uintptr(tabY), uintptr(tabW), uintptr(tabH), 1)
	}

	// Left history list
	moveWindow.Call(p.list, 0, uintptr(headerH+p.s(4)), uintptr(leftW), uintptr(bodyH-p.s(8)), 1)
	sendMessage.Call(p.list, lbSetItemHeight, 0, uintptr(p.s(rowBaseH)))

	// Right Elevated Preview Card interior
	cardL, cardT, cardR, cardB := p.previewCardRect()
	cardHeaderH := p.s(40)

	// Context action button ("打开原图" / "打开链接") in preview card header
	ctxW, ctxH := p.s(76), p.s(24)
	moveWindow.Call(p.contextButton, uintptr(cardR-ctxW-p.s(10)), uintptr(cardT+(cardHeaderH-ctxH)/2), uintptr(ctxW), uintptr(ctxH), 1)

	// Text/code/URL preview EDIT inside card body
	editL := cardL + p.s(2)
	editT := cardT + cardHeaderH + p.s(6)
	editW := (cardR - cardL) - p.s(4)
	editH := (cardB - editT) - p.s(8)
	moveWindow.Call(p.preview, uintptr(editL), uintptr(editT), uintptr(editW), uintptr(editH), 1)
	pad := uintptr(p.s(14))
	sendMessage.Call(p.preview, emSetMargins, 0x0003, (pad<<16)|pad)

	// Footer buttons (right aligned)
	btnY := h - footerH + p.s(7)
	btnH := p.s(26)
	moreW := p.s(64)
	connW := p.s(78)
	moveWindow.Call(p.moreButton, uintptr(w-p.s(14)-moreW), uintptr(btnY), uintptr(moreW), uintptr(btnH), 1)
	moveWindow.Call(p.connButton, uintptr(w-p.s(14)-moreW-p.s(8)-connW), uintptr(btnY), uintptr(connW), uintptr(btnH), 1)
}

func (p *windowsHistoryPanel) previewCardRect() (int, int, int, int) {
	pad := p.s(14)
	left := p.s(leftBaseW) + 1 + pad
	top := p.s(headerBaseH) + pad
	right := p.s(panelBaseWidth) - pad
	bottom := p.s(panelBaseHeight) - p.s(footerBaseH) - pad
	return left, top, right, bottom
}

func (p *windowsHistoryPanel) previewBodyRect() (int, int, int, int) {
	l, t, r, b := p.previewCardRect()
	return l + 1, t + p.s(40) + 1, r - 1, b - 1
}

func createNativeWindow(exStyle uint32, class, title string, style uint32, x, y, width, height int, parent, id, instance uintptr) uintptr {
	className, _ := windows.UTF16PtrFromString(class)
	windowTitle, _ := windows.UTF16PtrFromString(title)
	hwnd, _, _ := createWindow.Call(uintptr(exStyle), uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowTitle)),
		uintptr(style), uintptr(x), uintptr(y), uintptr(width), uintptr(height), parent, id, instance, 0)
	return hwnd
}

func historyWindowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	p := currentPanel
	if p != nil {
		switch message {
		case wmEraseBackground:
			p.eraseBackground(hwnd, wParam)
			return 1
		case wmPaint:
			p.paintBackground(hwnd)
			return 0
		case wmMeasureItem:
			if uint32(wParam) == listID && lParam != 0 {
				setMeasuredItemHeight(lParam, uint32(p.s(rowBaseH)))
				return 1
			}
		case wmDrawItem:
			if lParam != 0 {
				item := readDrawItem(lParam)
				if p.drawItem(&item) {
					return 1
				}
			}
		case wmCtlColorEdit, wmCtlColorListBox, wmCtlColorStatic:
			return p.controlColor(wParam, lParam)
		case wmSettingChange, wmSysColorChange, wmThemeChanged:
			p.syncDPIAndAppearance(false)
		case wmDestroy:
			p.releaseResources()
			currentPanelHwnd.Store(0)
			currentPanel = nil
		case wmActivate:
			if wParam&0xffff == 0 && !p.menuOpen {
				showWindow.Call(hwnd, 0)
			}
		case wmClose:
			p.hide()
			return 0
		case wmCommand:
			id, notification := uint16(wParam), uint16(wParam>>16)
			switch {
			case id == searchID && notification == editChanged:
				p.filter(readText(p.search))
			case id >= tabAllID && id <= tabFileID && notification == 0:
				p.selectTypeTab(int(id - tabAllID))
			case id == contextActionID && notification == 0:
				p.performContextAction()
			case id == connToggleID && notification == 0:
				p.toggleConnection()
			case id == moreMenuID && notification == 0:
				p.showMoreMenu()
			}
			return 0
		case wmAppStatus:
			p.refreshStatus()
			return 0
		case wmAppCopied:
			p.finishCopy()
			return 0
		case wmAppImage:
			p.finishImage()
			return 0
		case wmAppThumbReady:
			p.absorbPendingThumbs()
			return 0
		case wmAppReloaded:
			p.all = p.tray.items()
			p.filter(readText(p.search))
			return 0
		}
	}
	result, _, _ := defaultWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func historySearchProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	p := currentPanel
	if p == nil {
		result, _, _ := defaultWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
		return result
	}
	if message == wmKeyDown && p.handleKey(wParam) {
		return 0
	}
	result, _, _ := callWindowProc.Call(p.oldSearchProc, hwnd, uintptr(message), wParam, lParam)
	return result
}

func historyListProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	p := currentPanel
	if p == nil {
		result, _, _ := defaultWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
		return result
	}
	if message == wmKeyDown && p.handleKey(wParam) {
		return 0
	}
	if message == wmMouseMove {
		row, _, _ := sendMessage.Call(hwnd, lbItemFromPoint, 0, lParam)
		if uint16(row>>16) == 0 && int(uint16(row)) < len(p.visible) {
			p.selectRow(int(uint16(row)), false)
		}
	}
	if message == wmLeftBtnDown {
		row, _, _ := sendMessage.Call(hwnd, lbItemFromPoint, 0, lParam)
		if uint16(row>>16) == 0 && int(uint16(row)) < len(p.visible) {
			idx := int(uint16(row))
			p.selectRow(idx, false)
			p.copyRow(idx)
			return 0
		}
	}
	result, _, _ := callWindowProc.Call(p.oldListProc, hwnd, uintptr(message), wParam, lParam)
	return result
}

func (p *windowsHistoryPanel) selectTypeTab(tab int) {
	if tab < 0 || tab > 3 || tab == p.selectedTab {
		return
	}
	p.selectedTab = tab
	for _, btn := range p.tabButtons {
		invalidateRect.Call(btn, 0, 0)
	}
	p.filter(readText(p.search))
	setFocus.Call(p.search)
}

func (p *windowsHistoryPanel) filter(query string) {
	p.visible = FilterHistoryByTypeAndQuery(p.all, p.selectedTab, query, maxVisibleItems)
	sendMessage.Call(p.list, lbResetContent, 0, 0)
	for range p.visible {
		value, _ := windows.UTF16PtrFromString(" ")
		sendMessage.Call(p.list, lbAddString, 0, uintptr(unsafe.Pointer(value)))
	}
	p.selectedRow = -1
	if len(p.visible) == 0 {
		p.showEmptyPreview()
		p.invalidateHeaderAndCard()
		return
	}
	p.selectRow(0, true)
	p.invalidateHeaderAndCard()
}

func (p *windowsHistoryPanel) selectRow(row int, ensureVisible bool) {
	if row < 0 || row >= len(p.visible) {
		return
	}
	if p.selectedRow == row {
		return
	}
	p.selectedRow = row
	sendMessage.Call(p.list, lbSetCurrent, uintptr(row), 0)
	if ensureVisible {
		top, _, _ := sendMessage.Call(p.list, lbGetTopIndex, 0, 0)
		height, _, _ := sendMessage.Call(p.list, lbGetItemHeight, 0, 0)
		listH := p.s(panelBaseHeight-headerBaseH-footerBaseH) - p.s(8)
		if height > 0 && listH > 0 {
			visibleCount := max(1, listH/int(height))
			if row < int(top) {
				sendMessage.Call(p.list, lbSetTopIndex, uintptr(row), 0)
			} else if row >= int(top)+visibleCount {
				sendMessage.Call(p.list, lbSetTopIndex, uintptr(row-visibleCount+1), 0)
			}
		}
	}
	p.showPreview(p.visible[row])
}

func (p *windowsHistoryPanel) showEmptyPreview() {
	p.clearImage()
	p.selectedKind = VisualKindText
	p.previewTitle = ""
	p.previewMeta = ""
	p.previewError = ""
	p.contextPath = ""
	p.contextURL = ""
	p.contextLabel = ""
	showWindow.Call(p.contextButton, 0)
	showWindow.Call(p.preview, 0)
	p.invalidateCard()
}

func (p *windowsHistoryPanel) showPreview(item traymodel.HistoryItem) {
	p.clearImage()
	kind := ClassifyItem(item)
	p.selectedKind = kind
	p.previewTitle = ItemDisplayTitle(item, kind)
	p.previewMeta = ItemPreviewMeta(item, kind)
	p.previewError = ""
	p.contextPath = ""
	p.contextURL = ""
	p.contextLabel = ""

	switch kind {
	case VisualKindImage:
		showWindow.Call(p.preview, 0)
		if item.ImagePath != "" {
			p.contextPath = item.ImagePath
			p.contextLabel = "打开原图"
			setText(p.contextButton, p.contextLabel)
			showWindow.Call(p.contextButton, 5)
			p.imageLoading = true
			p.imageError = ""
			p.imageDimCaption = item.DisplaySize
			p.mu.Lock()
			gen := p.previewGeneration
			p.mu.Unlock()
			matteW, matteH := p.imageMatteInnerSize()
			go p.loadImage(item.ImagePath, gen, matteW, matteH, p.appearance.colors.matte)
		} else {
			showWindow.Call(p.contextButton, 0)
			p.imageLoading = false
			p.imageError = "历史图片缓存不可用"
		}
		p.invalidateCard()
		return

	case VisualKindFile:
		showWindow.Call(p.contextButton, 0)
		showWindow.Call(p.preview, 0)
		p.invalidateCard()
		return
	}

	// Text / Code / URL
	if kind == VisualKindURL {
		p.contextURL = strings.TrimSpace(item.Text)
		if p.contextURL == "" {
			p.contextURL = strings.TrimSpace(item.Preview)
		}
		p.contextLabel = "打开链接"
		setText(p.contextButton, p.contextLabel)
		showWindow.Call(p.contextButton, 5)
	} else {
		showWindow.Call(p.contextButton, 0)
	}

	// Switch preview font dynamically between monospace (Code/URL) and UI sans-serif
	font := p.appearance.previewFont
	if kind == VisualKindCode || kind == VisualKindURL {
		if p.appearance.monoFont != 0 {
			font = p.appearance.monoFont
		}
	}
	if font != 0 {
		sendMessage.Call(p.preview, wmSetFont, font, 1)
	}

	text := item.Text
	if text == "" {
		text = item.Preview
	}
	if item.Legacy {
		text = "[旧版历史摘要]\n\n" + text
	}
	runes := []rune(text)
	if len(runes) > 10000 {
		text = string(runes[:10000]) + "\n\n…（已截断显示，复制时保留完整原文）"
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	setText(p.preview, strings.ReplaceAll(text, "\n", "\r\n"))
	showWindow.Call(p.preview, 5)
	invalidateRect.Call(p.preview, 0, 1)
	p.invalidateCard()
}

func (p *windowsHistoryPanel) imageMatteInnerSize() (int, int) {
	l, t, r, b := p.previewBodyRect()
	w := (r - l) - p.s(48)
	h := (b - t) - p.s(76)
	return max(64, w), max(64, h)
}

func (p *windowsHistoryPanel) clearImage() {
	p.mu.Lock()
	p.previewGeneration++
	if p.pendingImage.bitmap != 0 {
		deleteObject.Call(p.pendingImage.bitmap)
		p.pendingImage = imageResult{}
	}
	p.mu.Unlock()

	if p.activeImageBitmap != 0 {
		deleteObject.Call(p.activeImageBitmap)
		p.activeImageBitmap = 0
	}
	p.activeImageW = 0
	p.activeImageH = 0
	p.imageLoading = false
	p.imageError = ""
	p.imageDimCaption = ""
}

func (p *windowsHistoryPanel) loadImage(path string, generation uint64, maxW, maxH int, background uint32) {
	bitmap, w, h, origW, origH, err := decodeScaledBitmap(path, maxW, maxH, background, false)
	p.mu.Lock()
	if generation != p.previewGeneration {
		p.mu.Unlock()
		if bitmap != 0 {
			deleteObject.Call(bitmap)
		}
		return
	}
	if p.pendingImage.bitmap != 0 {
		deleteObject.Call(p.pendingImage.bitmap)
	}
	p.pendingImage = imageResult{
		generation: generation,
		bitmap:     bitmap,
		width:      w,
		height:     h,
		origW:      origW,
		origH:      origH,
		err:        err,
	}
	p.mu.Unlock()
	postMessage.Call(p.hwnd, wmAppImage, 0, 0)
}

func (p *windowsHistoryPanel) finishImage() {
	p.mu.Lock()
	res := p.pendingImage
	p.pendingImage = imageResult{}
	valid := res.generation == p.previewGeneration
	p.mu.Unlock()

	if !valid {
		if res.bitmap != 0 {
			deleteObject.Call(res.bitmap)
		}
		return
	}
	p.imageLoading = false
	if res.bitmap == 0 || res.err != nil {
		if res.bitmap != 0 {
			deleteObject.Call(res.bitmap)
		}
		p.imageError = "历史图片缓存不可用，请在源设备重新复制"
		showWindow.Call(p.contextButton, 0)
		p.invalidateCard()
		return
	}
	if p.activeImageBitmap != 0 {
		deleteObject.Call(p.activeImageBitmap)
	}
	p.activeImageBitmap = res.bitmap
	p.activeImageW = res.width
	p.activeImageH = res.height
	px := fmt.Sprintf("%d × %d px", res.origW, res.origH)
	if p.selectedRow >= 0 && p.selectedRow < len(p.visible) && p.visible[p.selectedRow].DisplaySize != "" {
		p.imageDimCaption = px + "  ·  " + p.visible[p.selectedRow].DisplaySize
	} else {
		p.imageDimCaption = px
	}
	p.invalidateCard()
}

func (p *windowsHistoryPanel) requestThumbnail(path string, targetSize int) uintptr {
	if path == "" || targetSize <= 0 {
		return 0
	}
	p.thumbMu.Lock()
	if entry, ok := p.thumbCache[path]; ok && entry.size == targetSize {
		p.thumbMu.Unlock()
		return entry.bitmap
	}
	if p.thumbLoading[path] {
		p.thumbMu.Unlock()
		return 0
	}
	p.thumbLoading[path] = true
	bg := p.appearance.colors.matte
	p.thumbMu.Unlock()

	go func() {
		bmp, _, _, _, _, err := decodeScaledBitmap(path, targetSize, targetSize, bg, true)
		p.thumbMu.Lock()
		delete(p.thumbLoading, path)
		if err == nil && bmp != 0 {
			if old, exists := p.thumbPending[path]; exists && old.bitmap != 0 {
				deleteObject.Call(old.bitmap)
			}
			p.thumbPending[path] = thumbEntry{bitmap: bmp, size: targetSize}
			p.thumbMu.Unlock()
			postMessage.Call(p.hwnd, wmAppThumbReady, 0, 0)
			return
		}
		p.thumbMu.Unlock()
		if bmp != 0 {
			deleteObject.Call(bmp)
		}
	}()
	return 0
}

func (p *windowsHistoryPanel) absorbPendingThumbs() {
	p.thumbMu.Lock()
	if len(p.thumbPending) == 0 {
		p.thumbMu.Unlock()
		return
	}
	pending := p.thumbPending
	p.thumbPending = make(map[string]thumbEntry)
	for path, entry := range pending {
		if existing, ok := p.thumbCache[path]; ok && existing.bitmap != 0 {
			deleteObject.Call(existing.bitmap)
		} else {
			p.thumbOrder = append(p.thumbOrder, path)
		}
		p.thumbCache[path] = entry
		for len(p.thumbOrder) > maxThumbCache {
			evict := p.thumbOrder[0]
			p.thumbOrder = p.thumbOrder[1:]
			if old, ok := p.thumbCache[evict]; ok {
				if old.bitmap != 0 {
					deleteObject.Call(old.bitmap)
				}
				delete(p.thumbCache, evict)
			}
		}
	}
	p.thumbMu.Unlock()
	if p.list != 0 {
		invalidateRect.Call(p.list, 0, 0)
	}
}

func (p *windowsHistoryPanel) releaseThumbCache() {
	p.thumbMu.Lock()
	for _, entry := range p.thumbCache {
		if entry.bitmap != 0 {
			deleteObject.Call(entry.bitmap)
		}
	}
	for _, entry := range p.thumbPending {
		if entry.bitmap != 0 {
			deleteObject.Call(entry.bitmap)
		}
	}
	p.thumbCache = make(map[string]thumbEntry)
	p.thumbPending = make(map[string]thumbEntry)
	p.thumbOrder = nil
	p.thumbMu.Unlock()
}

func (p *windowsHistoryPanel) releaseResources() {
	p.clearImage()
	p.releaseThumbCache()
	p.appearance.release()
}

// decodeScaledBitmap decodes an image into a 32-bit top-down DIB section.
// If cropSquare is true, it center-crops to fill maxW x maxH cleanly (ideal for list thumbnails).
func decodeScaledBitmap(path string, maxW, maxH int, background uint32, cropSquare bool) (uintptr, int, int, int, int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, 0, 0, err
	}
	defer file.Close()
	source, _, err := image.Decode(file)
	if err != nil {
		return 0, 0, 0, 0, 0, err
	}
	bounds := source.Bounds()
	if bounds.Empty() {
		return 0, 0, 0, 0, 0, fmt.Errorf("empty image")
	}
	origW, origH := bounds.Dx(), bounds.Dy()
	srcRect := bounds
	dstW, dstH := origW, origH

	if cropSquare {
		dstW, dstH = maxW, maxH
		if origW*maxH > origH*maxW {
			cropW := max(1, origH*maxW/maxH)
			dx := (origW - cropW) / 2
			srcRect = image.Rect(bounds.Min.X+dx, bounds.Min.Y, bounds.Min.X+dx+cropW, bounds.Max.Y)
		} else {
			cropH := max(1, origW*maxH/maxW)
			dy := (origH - cropH) / 2
			srcRect = image.Rect(bounds.Min.X, bounds.Min.Y+dy, bounds.Max.X, bounds.Min.Y+dy+cropH)
		}
	} else {
		if origW*maxH > origH*maxW {
			dstH = max(1, origH*maxW/origW)
			dstW = maxW
		} else {
			dstW = max(1, origW*maxH/origH)
			dstH = maxH
		}
	}

	destination := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(destination, destination.Bounds(), source, srcRect, draw.Src, nil)

	info := bitmapInfo{
		Header: bitmapInfoHeader{
			Size:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:    int32(dstW),
			Height:   -int32(dstH),
			Planes:   1,
			BitCount: 32,
		},
	}
	var bits unsafe.Pointer
	bitmap, _, err := createDIBSection.Call(0, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return 0, 0, 0, 0, 0, fmt.Errorf("create image preview: %w", err)
	}
	pixels := unsafe.Slice((*byte)(bits), dstW*dstH*4)
	red, green, blue := background&0xff, (background>>8)&0xff, (background>>16)&0xff
	for i := 0; i < len(pixels); i += 4 {
		alpha := uint32(destination.Pix[i+3])
		pixels[i] = byte((uint32(destination.Pix[i+2])*alpha + blue*(255-alpha)) / 255)
		pixels[i+1] = byte((uint32(destination.Pix[i+1])*alpha + green*(255-alpha)) / 255)
		pixels[i+2] = byte((uint32(destination.Pix[i])*alpha + red*(255-alpha)) / 255)
		pixels[i+3] = 255
	}
	return bitmap, dstW, dstH, origW, origH, nil
}

func (p *windowsHistoryPanel) handleKey(key uintptr) bool {
	// Ctrl+1..9 instant copy
	if key >= 0x31 && key <= 0x39 {
		ctrlState, _, _ := getKeyState.Call(0x11) // VK_CONTROL
		if int16(ctrlState) < 0 {
			idx := int(key - 0x31)
			if idx < len(p.visible) {
				p.selectRow(idx, true)
				p.copyRow(idx)
				return true
			}
		}
		return false
	}

	switch key {
	case 0x1b: // Escape
		p.hide()
	case 0x0d: // Enter
		p.copyRow(p.selectedRow)
	case 0x26, 0x28: // Up / Down
		next := p.selectedRow
		if next < 0 {
			next = 0
		} else if key == 0x26 {
			next--
		} else {
			next++
		}
		p.selectRow(next, true)
	default:
		return false
	}
	return true
}

func (p *windowsHistoryPanel) copyRow(index int) {
	if index < 0 || index >= len(p.visible) || p.tray.copyHistory == nil {
		return
	}
	item := p.visible[index]
	if ClassifyItem(item) == VisualKindFile {
		// File items only keep transfer summary; stay open so user sees the hint clearly.
		return
	}
	id := item.ID
	go func() {
		err := p.tray.copyHistory(id)
		p.mu.Lock()
		p.copyError = err
		p.mu.Unlock()
		postMessage.Call(p.hwnd, wmAppCopied, 0, 0)
	}()
}

func (p *windowsHistoryPanel) finishCopy() {
	p.mu.Lock()
	err := p.copyError
	p.mu.Unlock()
	if err != nil {
		p.clearImage()
		p.previewError = err.Error()
		showWindow.Call(p.preview, 5)
		setText(p.preview, err.Error())
		p.invalidateCard()
		return
	}
	p.hide()
}

func (p *windowsHistoryPanel) performContextAction() {
	target := p.contextPath
	if target == "" {
		target = p.contextURL
	}
	if target == "" {
		return
	}
	p.hide()
	openWithShell(target)
}

func openWithShell(target string) {
	verb, _ := windows.UTF16PtrFromString("open")
	file, _ := windows.UTF16PtrFromString(target)
	shellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, 1)
}

func (p *windowsHistoryPanel) toggleConnection() {
	if p.isBusy {
		return
	}
	if p.isConnected {
		go p.tray.disconnect()
	} else {
		go p.tray.connect()
	}
}

func (p *windowsHistoryPanel) showMoreMenu() {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)

	serverURL := ""
	if p.tray.serverURL != nil {
		serverURL = strings.TrimSpace(p.tray.serverURL())
	}
	addMenuItem := func(id uintptr, label string, enabled bool) {
		flags := uintptr(0x0000) // MF_STRING
		if !enabled {
			flags |= 0x0001 // MF_GRAYED
		}
		text, _ := windows.UTF16PtrFromString(label)
		appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(text)))
	}
	addMenuItem(menuOpenWebID, "打开网页控制台", serverURL != "")
	addMenuItem(menuClearID, "清空历史记录", len(p.all) > 0 && p.tray.clearHistory != nil)
	appendMenu.Call(menu, 0x0800, 0, 0) // MF_SEPARATOR
	addMenuItem(menuQuitID, "退出 ClipCascade", true)

	var btnRect screenRect
	getWindowRect.Call(p.moreButton, uintptr(unsafe.Pointer(&btnRect)))
	p.menuOpen = true
	// TPM_RIGHTALIGN (0x0008) | TPM_BOTTOMALIGN (0x0020) | TPM_NONOTIFY (0x0080) | TPM_RETURNCMD (0x0100)
	cmd, _, _ := trackPopupMenu.Call(menu, 0x0008|0x0020|0x0080|0x0100, uintptr(btnRect.Right), uintptr(btnRect.Top-int32(p.s(4))), 0, p.hwnd, 0)
	p.menuOpen = false

	switch cmd {
	case menuOpenWebID:
		if serverURL != "" {
			p.hide()
			openWithShell(serverURL)
		}
	case menuClearID:
		if p.tray.clearHistory != nil {
			go func() {
				_ = p.tray.clearHistory()
				postMessage.Call(p.hwnd, wmAppReloaded, 0, 0)
			}()
		}
	case menuQuitID:
		p.hide()
		go p.tray.quit()
	}
}

func (p *windowsHistoryPanel) hide() {
	showWindow.Call(p.hwnd, 0)
	if p.previousWindow != 0 {
		setForegroundWindow.Call(p.previousWindow)
	}
}

func (p *windowsHistoryPanel) refreshStatus() {
	status := p.tray.currentStatus()
	p.isConnected = status == "Connected ✓"
	p.isBusy = status == "Connecting..." || status == "Reconnecting..."
	switch {
	case p.isConnected:
		p.statusText = "已连接 · E2EE 实时同步"
		setText(p.connButton, "断开连接")
		enableWindow.Call(p.connButton, 1)
	case p.isBusy:
		p.statusText = "正在连接服务端…"
		setText(p.connButton, "连接中…")
		enableWindow.Call(p.connButton, 0)
	case status == "Login Failed":
		p.statusText = "登录失败 · 请检查账号"
		setText(p.connButton, "重试连接")
		enableWindow.Call(p.connButton, 1)
	default:
		if status == "Disconnected" || status == "" {
			p.statusText = "未连接"
		} else {
			p.statusText = status
		}
		setText(p.connButton, "立即连接")
		enableWindow.Call(p.connButton, 1)
	}
	invalidateRect.Call(p.connButton, 0, 0)
	p.invalidateFooter()
}

func (p *windowsHistoryPanel) invalidateHeaderAndCard() {
	headerRect := screenRect{Left: 0, Top: 0, Right: int32(p.s(panelBaseWidth)), Bottom: int32(p.s(headerBaseH))}
	invalidateRect.Call(p.hwnd, uintptr(unsafe.Pointer(&headerRect)), 0)
	p.invalidateCard()
}

func (p *windowsHistoryPanel) invalidateCard() {
	l, t, r, b := p.previewCardRect()
	rect := screenRect{Left: int32(l), Top: int32(t), Right: int32(r), Bottom: int32(b)}
	invalidateRect.Call(p.hwnd, uintptr(unsafe.Pointer(&rect)), 0)
}

func (p *windowsHistoryPanel) invalidateFooter() {
	h := p.s(panelBaseHeight)
	rect := screenRect{Left: 0, Top: int32(h - p.s(footerBaseH)), Right: int32(p.s(panelBaseWidth)), Bottom: int32(h)}
	invalidateRect.Call(p.hwnd, uintptr(unsafe.Pointer(&rect)), 0)
}

func setText(hwnd uintptr, text string) {
	value, _ := windows.UTF16PtrFromString(strings.ReplaceAll(text, "\x00", ""))
	setWindowText.Call(hwnd, uintptr(unsafe.Pointer(value)))
}

func readText(hwnd uintptr) string {
	length, _, _ := getWindowTextLength.Call(hwnd)
	text := make([]uint16, int(length)+1)
	getWindowText.Call(hwnd, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
	return windows.UTF16ToString(text)
}

func (p *windowsHistoryPanel) position() {
	var cursor screenPoint
	if result, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); result == 0 {
		return
	}
	coordinates := uintptr(uint64(uint32(cursor.X)) | uint64(uint32(cursor.Y))<<32)
	monitor, _, _ := monitorFromPoint.Call(coordinates, 2)
	info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if result, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); result == 0 {
		return
	}
	w := int32(p.s(panelBaseWidth))
	h := int32(p.s(panelBaseHeight))
	gap := int32(p.s(8))
	x := max(info.Work.Left+gap, min(cursor.X-w*7/10, info.Work.Right-w-gap))
	y := max(info.Work.Top+gap, min(cursor.Y-h-gap, info.Work.Bottom-h-gap))
	if cursor.Y <= info.Work.Top+int32(p.s(60)) {
		y = info.Work.Top + gap
	}
	setWindowPos.Call(p.hwnd, ^uintptr(0), uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x0010)
}
