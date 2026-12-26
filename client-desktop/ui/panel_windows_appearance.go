//go:build windows

package ui

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	wmDestroy          = 0x0002
	wmPaint            = 0x000f
	wmEraseBackground  = 0x0014
	wmSysColorChange   = 0x0015
	wmSettingChange    = 0x001a
	wmDrawItem         = 0x002b
	wmMeasureItem      = 0x002c
	wmCtlColorEdit     = 0x0133
	wmCtlColorListBox  = 0x0134
	wmCtlColorStatic   = 0x0138
	wmThemeChanged     = 0x031a
	wmMouseLeave       = 0x02a3
	ownerDrawSelected  = 0x0001
	ownerDrawDisabled  = 0x0004
	ownerDrawFocus     = 0x0010
	transparentBkMode  = 1
	textAlignLeft      = 0x0000
	textAlignCenter    = 0x0001
	textAlignRight     = 0x0002
	textAlignVCenter   = 0x0004
	textSingleLine     = 0x0020
	textNoPrefix       = 0x0800
	textEndEllipsis    = 0x8000
	textPathEllipsis   = 0x4000
	trackMouseLeave    = 0x00000002
	spiGetHighContrast = 0x0042
	srcCopyROP         = 0x00CC0020
	cleartypeQuality   = 5
)

var (
	winDwm                = windows.NewLazySystemDLL("dwmapi.dll")
	winNtdll              = windows.NewLazySystemDLL("ntdll.dll")
	winUxtheme            = windows.NewLazySystemDLL("uxtheme.dll")
	dwmSetWindowAttribute = winDwm.NewProc("DwmSetWindowAttribute")
	setWindowTheme        = winUxtheme.NewProc("SetWindowTheme")
	rtlMoveMemory         = winNtdll.NewProc("RtlMoveMemory")

	beginPaint             = winUser32.NewProc("BeginPaint")
	endPaint               = winUser32.NewProc("EndPaint")
	getClientRect          = winUser32.NewProc("GetClientRect")
	fillRect               = winUser32.NewProc("FillRect")
	drawText               = winUser32.NewProc("DrawTextW")
	invalidateRect         = winUser32.NewProc("InvalidateRect")
	trackMouseEvent        = winUser32.NewProc("TrackMouseEvent")
	systemParametersInfo   = winUser32.NewProc("SystemParametersInfoW")
	getSysColor            = winUser32.NewProc("GetSysColor")
	createSolidBrush       = winGdi32.NewProc("CreateSolidBrush")
	createPen              = winGdi32.NewProc("CreatePen")
	createRoundRectRgn     = winGdi32.NewProc("CreateRoundRectRgn")
	selectClipRgn          = winGdi32.NewProc("SelectClipRgn")
	selectObject           = winGdi32.NewProc("SelectObject")
	setTextColor           = winGdi32.NewProc("SetTextColor")
	setBackgroundColor     = winGdi32.NewProc("SetBkColor")
	setBackgroundMode      = winGdi32.NewProc("SetBkMode")
	roundRect              = winGdi32.NewProc("RoundRect")
	ellipse                = winGdi32.NewProc("Ellipse")
	moveToEx               = winGdi32.NewProc("MoveToEx")
	lineTo                 = winGdi32.NewProc("LineTo")
	createCompatibleDC     = winGdi32.NewProc("CreateCompatibleDC")
	createCompatibleBitmap = winGdi32.NewProc("CreateCompatibleBitmap")
	bitBlt                 = winGdi32.NewProc("BitBlt")
	deleteDC               = winGdi32.NewProc("DeleteDC")
)

type panelColors struct {
	background   uint32 // Panel canvas
	surface      uint32 // Elevated preview card & input fill
	matte        uint32 // Image preview subtle matte backdrop
	track        uint32 // Segmented control pill track
	text         uint32 // Primary label
	muted        uint32 // Secondary metadata
	tertiary     uint32 // Quiet hints & shortcuts
	selected     uint32 // Selected list row fill
	selectedBdr  uint32 // Selected list row border
	selectedText uint32 // Selected list row primary text
	button       uint32
	buttonText   uint32
	hover        uint32
	pressed      uint32
	border       uint32
	hairline     uint32
	disabled     uint32
	accent       uint32
	statusGreen  uint32
	statusAmber  uint32
	statusRed    uint32

	// Semantic tile accents (fill, border, glyph)
	urlBg, urlBdr, urlFg       uint32
	codeBg, codeBdr, codeFg    uint32
	imgBg, imgBdr, imgFg       uint32
	fileBg, fileBdr, fileFg    uint32
	textBg, textBdr, textFg    uint32
	dark, highContrast, isWin11 bool
}

type windowsPanelAppearance struct {
	colors panelColors

	backgroundBrush uintptr
	surfaceBrush    uintptr
	matteBrush      uintptr
	trackBrush      uintptr
	selectedBrush   uintptr
	buttonBrush     uintptr
	hoverBrush      uintptr
	pressedBrush    uintptr

	borderPen      uintptr
	hairlinePen    uintptr
	selectedBdrPen uintptr
	mutedPen       uintptr
	accentPen      uintptr

	titleFont    uintptr // 13px semibold (list titles & badges)
	bodyFont     uintptr // 13px regular (search & status)
	metaFont     uintptr // 11px regular (metadata & hints)
	shortcutFont uintptr // 10.5px medium (Ctrl+1..9)
	previewFont  uintptr // 14px regular (prose preview)
	monoFont     uintptr // 13px Consolas (code/URL preview)
	monoIconFont uintptr // 11px Consolas bold (</> tile icon)
	buttonFont   uintptr // 12px medium (tabs & footer buttons)
	fileTitleFnt uintptr // 15px semibold (file preview card name)
}

// These structures match the Win32 owner-draw and paint structures on amd64.
type measureItemInfo struct {
	ControlType, ControlID, ItemID, ItemWidth, ItemHeight uint32
	ItemData                                              uintptr
}

type drawItemInfo struct {
	ControlType, ControlID, ItemID, ItemAction, ItemState uint32
	Control, DC                                           uintptr
	Rect                                                  screenRect
	ItemData                                              uintptr
}

type paintInfo struct {
	DC                   uintptr
	Erase                int32
	Paint                screenRect
	Restore, Incremental int32
	Reserved             [32]byte
}

type highContrastInfo struct {
	Size, Flags uint32
	Scheme      uintptr
}

type mouseTrackingInfo struct {
	Size, Flags uint32
	Window      uintptr
	HoverTime   uint32
}

func colorRGB(red, green, blue uint32) uint32 { return red | green<<8 | blue<<16 }

func systemColor(index uintptr) uint32 {
	color, _, _ := getSysColor.Call(index)
	return uint32(color)
}

func currentPanelColors() panelColors {
	highContrast := highContrastInfo{Size: uint32(unsafe.Sizeof(highContrastInfo{}))}
	if ok, _, _ := systemParametersInfo.Call(spiGetHighContrast, uintptr(highContrast.Size), uintptr(unsafe.Pointer(&highContrast)), 0); ok != 0 && highContrast.Flags&1 != 0 {
		bg, fg, sel, selFg, btn, btnFg, dis := systemColor(5), systemColor(8), systemColor(13), systemColor(14), systemColor(15), systemColor(18), systemColor(17)
		return panelColors{
			background: bg, surface: bg, matte: bg, track: bg,
			text: fg, muted: fg, tertiary: dis,
			selected: sel, selectedBdr: fg, selectedText: selFg,
			button: btn, buttonText: btnFg, hover: btn, pressed: btn,
			border: fg, hairline: fg, disabled: dis, accent: sel,
			statusGreen: sel, statusAmber: fg, statusRed: fg,
			urlBg: bg, urlBdr: fg, urlFg: fg,
			codeBg: bg, codeBdr: fg, codeFg: fg,
			imgBg: bg, imgBdr: fg, imgFg: fg,
			fileBg: bg, fileBdr: fg, fileFg: fg,
			textBg: bg, textBdr: fg, textFg: fg,
			highContrast: true,
		}
	}

	dark := false
	if key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE); err == nil {
		if value, _, err := key.GetIntegerValue("AppsUseLightTheme"); err == nil {
			dark = value == 0
		}
		key.Close()
	}

	if dark {
		return panelColors{
			background:   colorRGB(22, 27, 36),
			surface:      colorRGB(30, 37, 49),
			matte:        colorRGB(20, 25, 34),
			track:        colorRGB(15, 20, 28),
			text:         colorRGB(241, 245, 249),
			muted:        colorRGB(148, 163, 184),
			tertiary:     colorRGB(100, 116, 139),
			selected:     colorRGB(30, 49, 77),
			selectedBdr:  colorRGB(59, 108, 179),
			selectedText: colorRGB(248, 250, 252),
			button:       colorRGB(36, 45, 59),
			buttonText:   colorRGB(241, 245, 249),
			hover:        colorRGB(47, 59, 77),
			pressed:      colorRGB(60, 74, 96),
			border:       colorRGB(53, 65, 84),
			hairline:     colorRGB(41, 50, 66),
			disabled:     colorRGB(92, 107, 128),
			accent:       colorRGB(96, 165, 250),
			statusGreen:  colorRGB(52, 211, 153),
			statusAmber:  colorRGB(251, 191, 36),
			statusRed:    colorRGB(248, 113, 113),

			urlBg: colorRGB(25, 45, 74), urlBdr: colorRGB(49, 86, 140), urlFg: colorRGB(96, 165, 250),
			codeBg: colorRGB(36, 39, 74), codeBdr: colorRGB(71, 76, 145), codeFg: colorRGB(165, 180, 252),
			imgBg: colorRGB(49, 34, 71), imgBdr: colorRGB(96, 66, 138), imgFg: colorRGB(192, 132, 252),
			fileBg: colorRGB(59, 41, 24), fileBdr: colorRGB(115, 76, 38), fileFg: colorRGB(251, 146, 60),
			textBg: colorRGB(36, 44, 58), textBdr: colorRGB(58, 70, 90), textFg: colorRGB(148, 163, 184),
			dark: true,
		}
	}

	return panelColors{
		background:   colorRGB(246, 248, 251),
		surface:      colorRGB(255, 255, 255),
		matte:        colorRGB(241, 245, 249),
		track:        colorRGB(234, 239, 246),
		text:         colorRGB(15, 23, 42),
		muted:        colorRGB(100, 116, 139),
		tertiary:     colorRGB(148, 163, 184),
		selected:     colorRGB(235, 243, 255),
		selectedBdr:  colorRGB(181, 210, 255),
		selectedText: colorRGB(15, 23, 42),
		button:       colorRGB(255, 255, 255),
		buttonText:   colorRGB(30, 41, 59),
		hover:        colorRGB(241, 245, 249),
		pressed:      colorRGB(226, 232, 240),
		border:       colorRGB(217, 224, 234),
		hairline:     colorRGB(228, 233, 241),
		disabled:     colorRGB(148, 163, 184),
		accent:       colorRGB(37, 99, 235),
		statusGreen:  colorRGB(16, 185, 129),
		statusAmber:  colorRGB(245, 158, 11),
		statusRed:    colorRGB(239, 68, 68),

		urlBg: colorRGB(232, 241, 255), urlBdr: colorRGB(191, 219, 254), urlFg: colorRGB(37, 99, 235),
		codeBg: colorRGB(238, 242, 255), codeBdr: colorRGB(199, 210, 254), codeFg: colorRGB(79, 70, 229),
		imgBg: colorRGB(245, 240, 255), imgBdr: colorRGB(221, 214, 254), imgFg: colorRGB(124, 58, 237),
		fileBg: colorRGB(255, 244, 230), fileBdr: colorRGB(254, 215, 170), fileFg: colorRGB(234, 88, 12),
		textBg: colorRGB(241, 245, 249), textBdr: colorRGB(220, 227, 237), textFg: colorRGB(100, 116, 139),
	}
}

func solidBrush(color uint32) uintptr {
	brush, _, _ := createSolidBrush.Call(uintptr(color))
	return brush
}

func colorPen(color uint32) uintptr {
	pen, _, _ := createPen.Call(0, 1, uintptr(color))
	return pen
}

func createUIFont(family string, px int, weight int) uintptr {
	if px < 9 {
		px = 9
	}
	name, _ := windows.UTF16PtrFromString(family)
	negHeight := ^uintptr(px - 1) // -px in two's complement
	font, _, _ := createFont.Call(
		negHeight, 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, cleartypeQuality, 0,
		uintptr(unsafe.Pointer(name)),
	)
	return font
}

func newWindowsPanelAppearance(dpi uint32) windowsPanelAppearance {
	colors := currentPanelColors()
	s := func(dip int) int { return ScaleDIP(dip, dpi) }
	uiFamily := "Microsoft YaHei UI"
	monoFamily := "Consolas"
	return windowsPanelAppearance{
		colors:          colors,
		backgroundBrush: solidBrush(colors.background),
		surfaceBrush:    solidBrush(colors.surface),
		matteBrush:      solidBrush(colors.matte),
		trackBrush:      solidBrush(colors.track),
		selectedBrush:   solidBrush(colors.selected),
		buttonBrush:     solidBrush(colors.button),
		hoverBrush:      solidBrush(colors.hover),
		pressedBrush:    solidBrush(colors.pressed),
		borderPen:       colorPen(colors.border),
		hairlinePen:     colorPen(colors.hairline),
		selectedBdrPen:  colorPen(colors.selectedBdr),
		mutedPen:        colorPen(colors.muted),
		accentPen:       colorPen(colors.accent),

		titleFont:    createUIFont(uiFamily, s(13), 600),
		bodyFont:     createUIFont(uiFamily, s(13), 400),
		metaFont:     createUIFont(uiFamily, s(11), 400),
		shortcutFont: createUIFont(monoFamily, s(11), 400),
		previewFont:  createUIFont(uiFamily, s(14), 400),
		monoFont:     createUIFont(monoFamily, s(13), 400),
		monoIconFont: createUIFont(monoFamily, s(11), 700),
		buttonFont:   createUIFont(uiFamily, s(12), 400),
		fileTitleFnt: createUIFont(uiFamily, s(15), 600),
	}
}

func (a *windowsPanelAppearance) release() {
	for _, object := range []uintptr{
		a.backgroundBrush, a.surfaceBrush, a.matteBrush, a.trackBrush,
		a.selectedBrush, a.buttonBrush, a.hoverBrush, a.pressedBrush,
		a.borderPen, a.hairlinePen, a.selectedBdrPen, a.mutedPen, a.accentPen,
		a.titleFont, a.bodyFont, a.metaFont, a.shortcutFont,
		a.previewFont, a.monoFont, a.monoIconFont, a.buttonFont, a.fileTitleFnt,
	} {
		if object != 0 {
			deleteObject.Call(object)
		}
	}
	*a = windowsPanelAppearance{}
}

func (p *windowsHistoryPanel) applyFonts() {
	body := p.appearance.bodyFont
	if body == 0 {
		body, _, _ = getStockObject.Call(17)
	}
	for _, child := range []uintptr{p.search, p.list} {
		if child != 0 {
			sendMessage.Call(child, wmSetFont, body, 1)
		}
	}
	if p.preview != 0 {
		pf := p.appearance.previewFont
		if p.selectedKind == VisualKindCode || p.selectedKind == VisualKindURL {
			if p.appearance.monoFont != 0 {
				pf = p.appearance.monoFont
			}
		}
		if pf == 0 {
			pf = body
		}
		sendMessage.Call(p.preview, wmSetFont, pf, 1)
	}
	bf := p.appearance.buttonFont
	if bf == 0 {
		bf = body
	}
	for _, btn := range p.allButtons() {
		if btn != 0 {
			sendMessage.Call(btn, wmSetFont, bf, 1)
		}
	}
}

func (p *windowsHistoryPanel) syncDPIAndAppearance(force bool) bool {
	if p.hwnd == 0 {
		return false
	}
	nextDPI := p.windowDPI()
	nextColors := currentPanelColors()
	if !force && nextDPI == p.dpi && nextColors.dark == p.appearance.colors.dark && nextColors.highContrast == p.appearance.colors.highContrast {
		return false
	}
	dpiChanged := nextDPI != p.dpi
	p.dpi = nextDPI
	old := p.appearance
	p.appearance = newWindowsPanelAppearance(p.dpi)
	p.applyWindowChrome()
	if dpiChanged {
		p.releaseThumbCache()
		p.layoutControls()
	}
	p.applyFonts()
	old.release()

	invalidateRect.Call(p.hwnd, 0, 1)
	for _, child := range append([]uintptr{p.search, p.list, p.preview}, p.allButtons()...) {
		if child != 0 {
			invalidateRect.Call(child, 0, 1)
		}
	}
	if p.selectedRow >= 0 && p.selectedRow < len(p.visible) {
		p.showPreview(p.visible[p.selectedRow])
	}
	return dpiChanged
}

func (p *windowsHistoryPanel) applyWindowChrome() {
	if p.hwnd == 0 || dwmSetWindowAttribute.Find() != nil {
		return
	}
	dark := int32(0)
	if p.appearance.colors.dark {
		dark = 1
	}
	// DWMWA_USE_IMMERSIVE_DARK_MODE (20)
	dwmSetWindowAttribute.Call(p.hwnd, 20, uintptr(unsafe.Pointer(&dark)), unsafe.Sizeof(dark))
	// DWMWA_WINDOW_CORNER_PREFERENCE (33) = DWMWCP_ROUND (2) -> crisp Win11 rounded corners + native drop shadow!
	cornerPref := int32(2)
	hr, _, _ := dwmSetWindowAttribute.Call(p.hwnd, 33, uintptr(unsafe.Pointer(&cornerPref)), unsafe.Sizeof(cornerPref))
	p.appearance.colors.isWin11 = (hr == 0)
	// DWMWA_BORDER_COLOR (34)
	borderCol := p.appearance.colors.border
	dwmSetWindowAttribute.Call(p.hwnd, 34, uintptr(unsafe.Pointer(&borderCol)), unsafe.Sizeof(borderCol))

	// Match native scrollbar appearance to Windows 10/11 Dark/Light theme
	if setWindowTheme.Find() == nil {
		themeName := "Explorer"
		if p.appearance.colors.dark {
			themeName = "DarkMode_Explorer"
		}
		themePtr, _ := windows.UTF16PtrFromString(themeName)
		for _, ctrl := range []uintptr{p.list, p.preview} {
			if ctrl != 0 {
				setWindowTheme.Call(ctrl, uintptr(unsafe.Pointer(themePtr)), 0)
			}
		}
	}
}

func (p *windowsHistoryPanel) eraseBackground(hwnd, dc uintptr) {
	var rect screenRect
	if ok, _, _ := getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok != 0 {
		fillRect.Call(dc, uintptr(unsafe.Pointer(&rect)), p.appearance.backgroundBrush)
	}
}

func (p *windowsHistoryPanel) paintBackground(hwnd uintptr) {
	var paint paintInfo
	dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
	if dc == 0 {
		return
	}
	defer endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))

	var client screenRect
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
	cw := int(client.Right - client.Left)
	ch := int(client.Bottom - client.Top)
	if cw <= 0 || ch <= 0 {
		return
	}

	// Double-buffer the whole frame so redrawing preview cards/status never flickers
	memDC, _, _ := createCompatibleDC.Call(dc)
	memBmp, _, _ := createCompatibleBitmap.Call(dc, uintptr(cw), uintptr(ch))
	if memDC != 0 && memBmp != 0 {
		oldBmp, _, _ := selectObject.Call(memDC, memBmp)
		p.paintScene(memDC, client)
		bitBlt.Call(dc, 0, 0, uintptr(cw), uintptr(ch), memDC, 0, 0, srcCopyROP)
		selectObject.Call(memDC, oldBmp)
		deleteObject.Call(memBmp)
		deleteDC.Call(memDC)
		return
	}
	if memBmp != 0 {
		deleteObject.Call(memBmp)
	}
	if memDC != 0 {
		deleteDC.Call(memDC)
	}
	p.paintScene(dc, client)
}

func (p *windowsHistoryPanel) paintScene(dc uintptr, client screenRect) {
	colors := p.appearance.colors
	w := int(client.Right)
	h := int(client.Bottom)
	headerH := p.s(headerBaseH)
	footerH := p.s(footerBaseH)
	leftW := p.s(leftBaseW)

	// Base background
	fillRect.Call(dc, uintptr(unsafe.Pointer(&client)), p.appearance.backgroundBrush)

	// Subtle outer border on Windows 10 (Win11 uses DWMWA_BORDER_COLOR)
	if !colors.isWin11 {
		nullBrush, _, _ := getStockObject.Call(5)
		drawRounded(dc, screenRect{Left: 0, Top: 0, Right: int32(w), Bottom: int32(h)}, nullBrush, p.appearance.borderPen, 0)
	}

	// ── 1. Top Header Bar ──
	// Rounded Search Pill
	searchRect := screenRect{Left: int32(p.s(14)), Top: int32(p.s(10)), Right: int32(p.s(322)), Bottom: int32(p.s(42))}
	drawRounded(dc, searchRect, p.appearance.surfaceBrush, p.appearance.borderPen, uintptr(p.s(14)))
	// Magnifying glass vector icon
	drawSearchGlyph(dc, p.s(22), p.s(19), p.s(13), p.appearance.mutedPen)

	// Segmented Filter Pill Track
	trackRect := screenRect{Left: int32(p.s(348)), Top: int32(p.s(11)), Right: int32(p.s(588)), Bottom: int32(p.s(41))}
	nullPen, _, _ := getStockObject.Call(8)
	drawRounded(dc, trackRect, p.appearance.trackBrush, nullPen, uintptr(p.s(12)))

	// Item Count Label (right-aligned in header)
	var countStr string
	if len(p.visible) == len(p.all) {
		countStr = fmt.Sprintf("%d 条记录", len(p.visible))
	} else {
		countStr = fmt.Sprintf("%d / %d 条", len(p.visible), len(p.all))
	}
	countRect := screenRect{Left: int32(p.s(596)), Top: int32(p.s(14)), Right: int32(w - p.s(16)), Bottom: int32(p.s(38))}
	drawPanelText(dc, countStr, countRect, colors.muted, p.appearance.metaFont, textSingleLine|textAlignRight|textAlignVCenter|textNoPrefix)

	// Header & Footer & Vertical Dividers
	drawLine(dc, 0, headerH, w, headerH, p.appearance.hairlinePen)
	drawLine(dc, leftW, headerH, leftW, h-footerH, p.appearance.hairlinePen)
	drawLine(dc, 0, h-footerH, w, h-footerH, p.appearance.hairlinePen)

	// ── 2. Right Elevated Preview Card ──
	p.paintPreviewCard(dc)

	// ── 3. Bottom Footer Bar ──
	dotColor := colors.tertiary
	if p.isConnected {
		dotColor = colors.statusGreen
	} else if p.isBusy {
		dotColor = colors.statusAmber
	} else if strings.Contains(p.statusText, "失败") {
		dotColor = colors.statusRed
	}
	dotY := h - footerH + p.s(16)
	dotSz := p.s(8)
	dotBrush := solidBrush(dotColor)
	if dotBrush != 0 {
		oldB, _, _ := selectObject.Call(dc, dotBrush)
		oldP, _, _ := selectObject.Call(dc, nullPen)
		ellipse.Call(dc, uintptr(p.s(16)), uintptr(dotY), uintptr(p.s(16)+dotSz), uintptr(dotY+dotSz))
		selectObject.Call(dc, oldP)
		selectObject.Call(dc, oldB)
		deleteObject.Call(dotBrush)
	}

	statusColor := colors.muted
	if p.isBusy {
		statusColor = colors.statusAmber
	} else if strings.Contains(p.statusText, "失败") {
		statusColor = colors.statusRed
	}
	statusRect := screenRect{Left: int32(p.s(30)), Top: int32(h - footerH), Right: int32(p.s(260)), Bottom: int32(h)}
	drawPanelText(dc, p.statusText, statusRect, statusColor, p.appearance.bodyFont, textSingleLine|textAlignLeft|textAlignVCenter|textEndEllipsis|textNoPrefix)

	hintRect := screenRect{Left: int32(p.s(266)), Top: int32(h - footerH), Right: int32(w - p.s(176)), Bottom: int32(h)}
	drawPanelText(dc, "单击即复制 · Ctrl+1–9 快选 · Enter 回填 · Esc", hintRect, colors.tertiary, p.appearance.metaFont, textSingleLine|textAlignRight|textAlignVCenter|textNoPrefix)
}

func (p *windowsHistoryPanel) paintPreviewCard(dc uintptr) {
	colors := p.appearance.colors
	cardL, cardT, cardR, cardB := p.previewCardRect()
	cardRect := screenRect{Left: int32(cardL), Top: int32(cardT), Right: int32(cardR), Bottom: int32(cardB)}
	drawRounded(dc, cardRect, p.appearance.surfaceBrush, p.appearance.borderPen, uintptr(p.s(18)))

	cardHeaderH := p.s(40)
	drawLine(dc, cardL+1, cardT+cardHeaderH, cardR-1, cardT+cardHeaderH, p.appearance.hairlinePen)

	// Empty state
	if len(p.visible) == 0 || p.selectedRow < 0 || p.selectedRow >= len(p.visible) {
		hdrRect := screenRect{Left: int32(cardL + p.s(14)), Top: int32(cardT), Right: int32(cardR - p.s(14)), Bottom: int32(cardT + cardHeaderH)}
		drawPanelText(dc, "预览", hdrRect, colors.muted, p.appearance.titleFont, textSingleLine|textAlignLeft|textAlignVCenter|textNoPrefix)

		bl, bt, br, bb := p.previewBodyRect()
		midX := (bl + br) / 2
		midY := (bt + bb) / 2
		tileSz := p.s(54)
		p.drawKindTile(dc, screenRect{
			Left: int32(midX - tileSz/2), Top: int32(midY - p.s(64)),
			Right: int32(midX + tileSz/2), Bottom: int32(midY - p.s(64) + tileSz),
		}, VisualKindText, 0)

		t1 := screenRect{Left: int32(bl + p.s(20)), Top: int32(midY), Right: int32(br - p.s(20)), Bottom: int32(midY + p.s(24))}
		drawPanelText(dc, "暂无匹配的剪贴板记录", t1, colors.text, p.appearance.titleFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)
		t2 := screenRect{Left: int32(bl + p.s(20)), Top: int32(midY + p.s(26)), Right: int32(br - p.s(20)), Bottom: int32(midY + p.s(46))}
		drawPanelText(dc, "在任意设备复制文字、截图或文件后，这里会实时同步显示", t2, colors.muted, p.appearance.metaFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)
		return
	}

	// Card Header Pill Badge + Metadata
	bgCol, bdrCol, fgCol := p.kindColors(p.selectedKind)
	badgeRect := screenRect{
		Left:   int32(cardL + p.s(12)),
		Top:    int32(cardT + p.s(10)),
		Right:  int32(cardL + p.s(54)),
		Bottom: int32(cardT + p.s(30)),
	}
	bgBrush := solidBrush(bgCol)
	bdrPen := colorPen(bdrCol)
	if bgBrush != 0 && bdrPen != 0 {
		drawRounded(dc, badgeRect, bgBrush, bdrPen, uintptr(p.s(10)))
	}
	if bgBrush != 0 {
		deleteObject.Call(bgBrush)
	}
	if bdrPen != 0 {
		deleteObject.Call(bdrPen)
	}
	drawPanelText(dc, KindLabel(p.selectedKind), badgeRect, fgCol, p.appearance.metaFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)

	metaRight := cardR - p.s(14)
	if p.contextLabel != "" {
		metaRight = cardR - p.s(96)
	}
	metaRect := screenRect{Left: int32(cardL + p.s(62)), Top: int32(cardT), Right: int32(metaRight), Bottom: int32(cardT + cardHeaderH)}
	drawPanelText(dc, p.previewMeta, metaRect, colors.muted, p.appearance.metaFont, textSingleLine|textAlignLeft|textAlignVCenter|textEndEllipsis|textNoPrefix)

	// Body rendering for Image & File (Text/Code/URL uses child EDIT control)
	bl, bt, br, bb := p.previewBodyRect()
	switch p.selectedKind {
	case VisualKindImage:
		matteRect := screenRect{
			Left:   int32(bl + p.s(16)),
			Top:    int32(bt + p.s(14)),
			Right:  int32(br - p.s(16)),
			Bottom: int32(bb - p.s(42)),
		}
		drawRounded(dc, matteRect, p.appearance.matteBrush, p.appearance.hairlinePen, uintptr(p.s(14)))

		if p.activeImageBitmap != 0 && p.activeImageW > 0 && p.activeImageH > 0 {
			mw := int(matteRect.Right - matteRect.Left)
			mh := int(matteRect.Bottom - matteRect.Top)
			ix := int(matteRect.Left) + (mw-p.activeImageW)/2
			iy := int(matteRect.Top) + (mh-p.activeImageH)/2
			imgDC, _, _ := createCompatibleDC.Call(dc)
			if imgDC != 0 {
				oldBmp, _, _ := selectObject.Call(imgDC, p.activeImageBitmap)
				clipRgn, _, _ := createRoundRectRgn.Call(uintptr(ix), uintptr(iy), uintptr(ix+p.activeImageW+1), uintptr(iy+p.activeImageH+1), uintptr(p.s(10)), uintptr(p.s(10)))
				if clipRgn != 0 {
					selectClipRgn.Call(dc, clipRgn)
				}
				bitBlt.Call(dc, uintptr(ix), uintptr(iy), uintptr(p.activeImageW), uintptr(p.activeImageH), imgDC, 0, 0, srcCopyROP)
				if clipRgn != 0 {
					selectClipRgn.Call(dc, 0)
					deleteObject.Call(clipRgn)
				}
				selectObject.Call(imgDC, oldBmp)
				deleteDC.Call(imgDC)
			}
		} else {
			msg := "正在加载高清预览…"
			if !p.imageLoading && p.imageError != "" {
				msg = p.imageError
			}
			drawPanelText(dc, msg, matteRect, colors.muted, p.appearance.bodyFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)
		}

		capText := p.imageDimCaption
		if capText == "" {
			capText = "单击左侧条目即可直接复制该图片"
		}
		capRect := screenRect{Left: int32(bl + p.s(16)), Top: int32(bb - p.s(34)), Right: int32(br - p.s(16)), Bottom: int32(bb - p.s(10))}
		drawPanelText(dc, capText, capRect, colors.muted, p.appearance.metaFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)

	case VisualKindFile:
		midX := (bl + br) / 2
		midY := (bt + bb) / 2
		tileSz := p.s(68)
		p.drawKindTile(dc, screenRect{
			Left: int32(midX - tileSz/2), Top: int32(midY - p.s(82)),
			Right: int32(midX + tileSz/2), Bottom: int32(midY - p.s(82) + tileSz),
		}, VisualKindFile, 0)

		nameRect := screenRect{Left: int32(bl + p.s(24)), Top: int32(midY), Right: int32(br - p.s(24)), Bottom: int32(midY + p.s(26))}
		drawPanelText(dc, p.previewTitle, nameRect, colors.text, p.appearance.fileTitleFnt, textSingleLine|textAlignCenter|textAlignVCenter|textPathEllipsis|textNoPrefix)

		sizeLabel := "已同步剪贴板文件"
		if item := p.visible[p.selectedRow]; item.DisplaySize != "" {
			sizeLabel = "文件大小 · " + item.DisplaySize
		}
		szRect := screenRect{Left: int32(bl + p.s(24)), Top: int32(midY + p.s(28)), Right: int32(br - p.s(24)), Bottom: int32(midY + p.s(48))}
		drawPanelText(dc, sizeLabel, szRect, colors.muted, p.appearance.bodyFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)

		hintRect := screenRect{Left: int32(bl + p.s(20)), Top: int32(midY + p.s(60)), Right: int32(br - p.s(20)), Bottom: int32(midY + p.s(80))}
		drawPanelText(dc, "文件历史仅保留传输摘要（文本与图片支持单击即复制）", hintRect, colors.tertiary, p.appearance.metaFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)
	}
}

func (p *windowsHistoryPanel) controlColor(dc, child uintptr) uintptr {
	colors := p.appearance.colors
	switch child {
	case p.search:
		setTextColor.Call(dc, uintptr(colors.text))
		setBackgroundColor.Call(dc, uintptr(colors.surface))
		return p.appearance.surfaceBrush
	case p.preview:
		fg := colors.text
		if p.previewError != "" {
			fg = colors.statusRed
		} else if p.selectedKind == VisualKindURL {
			fg = colors.accent
		}
		setTextColor.Call(dc, uintptr(fg))
		setBackgroundColor.Call(dc, uintptr(colors.surface))
		return p.appearance.surfaceBrush
	default:
		setTextColor.Call(dc, uintptr(colors.text))
		setBackgroundColor.Call(dc, uintptr(colors.background))
		return p.appearance.backgroundBrush
	}
}

// The LPARAM for these messages is memory owned by Windows for the duration
// of the callback. Copy it instead of turning an arbitrary uintptr into a Go pointer.
func setMeasuredItemHeight(address uintptr, height uint32) {
	var item measureItemInfo
	rtlMoveMemory.Call(address+unsafe.Offsetof(item.ItemHeight), uintptr(unsafe.Pointer(&height)), unsafe.Sizeof(height))
}

func readDrawItem(address uintptr) drawItemInfo {
	var item drawItemInfo
	rtlMoveMemory.Call(uintptr(unsafe.Pointer(&item)), address, unsafe.Sizeof(item))
	return item
}

func drawRounded(dc uintptr, rect screenRect, brush, pen uintptr, radius uintptr) {
	oldBrush, _, _ := selectObject.Call(dc, brush)
	oldPen, _, _ := selectObject.Call(dc, pen)
	roundRect.Call(dc, uintptr(rect.Left), uintptr(rect.Top), uintptr(rect.Right), uintptr(rect.Bottom), radius, radius)
	selectObject.Call(dc, oldPen)
	selectObject.Call(dc, oldBrush)
}

func drawLine(dc uintptr, x1, y1, x2, y2 int, pen uintptr) {
	oldPen, _, _ := selectObject.Call(dc, pen)
	moveToEx.Call(dc, uintptr(x1), uintptr(y1), 0)
	lineTo.Call(dc, uintptr(x2), uintptr(y2))
	selectObject.Call(dc, oldPen)
}

func drawSearchGlyph(dc uintptr, x, y, size int, pen uintptr) {
	oldPen, _, _ := selectObject.Call(dc, pen)
	nullBrush, _, _ := getStockObject.Call(5)
	oldBrush, _, _ := selectObject.Call(dc, nullBrush)
	r := size * 7 / 10
	ellipse.Call(dc, uintptr(x), uintptr(y), uintptr(x+r), uintptr(y+r))
	moveToEx.Call(dc, uintptr(x+r-2), uintptr(y+r-2), 0)
	lineTo.Call(dc, uintptr(x+size), uintptr(y+size))
	selectObject.Call(dc, oldBrush)
	selectObject.Call(dc, oldPen)
}

func drawPanelText(dc uintptr, value string, rect screenRect, color uint32, font uintptr, flags uintptr) {
	value = strings.ReplaceAll(value, "\x00", "")
	text, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return
	}
	oldFont := uintptr(0)
	if font != 0 {
		oldFont, _, _ = selectObject.Call(dc, font)
	}
	oldMode, _, _ := setBackgroundMode.Call(dc, transparentBkMode)
	oldColor, _, _ := setTextColor.Call(dc, uintptr(color))
	drawText.Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&rect)), flags)
	setTextColor.Call(dc, oldColor)
	setBackgroundMode.Call(dc, oldMode)
	if oldFont != 0 {
		selectObject.Call(dc, oldFont)
	}
}

func (p *windowsHistoryPanel) kindColors(kind ItemVisualKind) (bg, bdr, fg uint32) {
	c := p.appearance.colors
	switch kind {
	case VisualKindURL:
		return c.urlBg, c.urlBdr, c.urlFg
	case VisualKindCode:
		return c.codeBg, c.codeBdr, c.codeFg
	case VisualKindImage:
		return c.imgBg, c.imgBdr, c.imgFg
	case VisualKindFile:
		return c.fileBg, c.fileBdr, c.fileFg
	default:
		return c.textBg, c.textBdr, c.textFg
	}
}

func (p *windowsHistoryPanel) drawKindTile(dc uintptr, rect screenRect, kind ItemVisualKind, thumbBmp uintptr) {
	tw := int(rect.Right - rect.Left)
	th := int(rect.Bottom - rect.Top)
	radius := uintptr(max(8, tw/3))

	if kind == VisualKindImage && thumbBmp != 0 {
		imgDC, _, _ := createCompatibleDC.Call(dc)
		if imgDC != 0 {
			oldBmp, _, _ := selectObject.Call(imgDC, thumbBmp)
			clipRgn, _, _ := createRoundRectRgn.Call(uintptr(rect.Left), uintptr(rect.Top), uintptr(rect.Right+1), uintptr(rect.Bottom+1), radius, radius)
			if clipRgn != 0 {
				selectClipRgn.Call(dc, clipRgn)
			}
			bitBlt.Call(dc, uintptr(rect.Left), uintptr(rect.Top), uintptr(tw), uintptr(th), imgDC, 0, 0, srcCopyROP)
			if clipRgn != 0 {
				selectClipRgn.Call(dc, 0)
				deleteObject.Call(clipRgn)
			}
			selectObject.Call(imgDC, oldBmp)
			deleteDC.Call(imgDC)
		}
		nullBrush, _, _ := getStockObject.Call(5)
		drawRounded(dc, rect, nullBrush, p.appearance.borderPen, radius)
		return
	}

	bgCol, bdrCol, fgCol := p.kindColors(kind)
	bgBrush := solidBrush(bgCol)
	bdrPen := colorPen(bdrCol)
	if bgBrush != 0 && bdrPen != 0 {
		drawRounded(dc, rect, bgBrush, bdrPen, radius)
	}
	if bgBrush != 0 {
		deleteObject.Call(bgBrush)
	}
	if bdrPen != 0 {
		deleteObject.Call(bdrPen)
	}

	// Crisp geometric vector glyphs (zero missing emoji / Segoe Fluent Icons tofu on Win10!)
	fgPen := colorPen(fgCol)
	if fgPen == 0 {
		return
	}
	defer deleteObject.Call(fgPen)
	nullBrush, _, _ := getStockObject.Call(5)

	cx := int(rect.Left) + tw/2
	cy := int(rect.Top) + th/2

	switch kind {
	case VisualKindCode:
		drawPanelText(dc, "</>", rect, fgCol, p.appearance.monoIconFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)

	case VisualKindURL:
		// Interlocked link capsules
		u := max(3, tw/9)
		drawRounded(dc, screenRect{Left: int32(cx - u*2 - 1), Top: int32(cy - u), Right: int32(cx + 2), Bottom: int32(cy + u)}, nullBrush, fgPen, uintptr(u*2))
		drawRounded(dc, screenRect{Left: int32(cx - 2), Top: int32(cy - u), Right: int32(cx + u*2 + 1), Bottom: int32(cy + u)}, nullBrush, fgPen, uintptr(u*2))

	case VisualKindImage:
		// Crisp framed mountain + sun glyph
		pad := max(7, tw*24/100)
		fr := screenRect{Left: int32(int(rect.Left) + pad), Top: int32(int(rect.Top) + pad + 1), Right: int32(int(rect.Right) - pad), Bottom: int32(int(rect.Bottom) - pad - 1)}
		drawRounded(dc, fr, nullBrush, fgPen, 4)
		oldP, _, _ := selectObject.Call(dc, fgPen)
		moveToEx.Call(dc, uintptr(fr.Left+2), uintptr(fr.Bottom-3), 0)
		lineTo.Call(dc, uintptr(cx-2), uintptr(cy))
		lineTo.Call(dc, uintptr(cx+2), uintptr(fr.Bottom-5))
		lineTo.Call(dc, uintptr(fr.Right-5), uintptr(cy+1))
		lineTo.Call(dc, uintptr(fr.Right-2), uintptr(fr.Bottom-3))
		selectObject.Call(dc, oldP)

	case VisualKindFile:
		// Crisp folded-corner page icon
		pw := max(12, tw*42/100)
		ph := max(15, th*52/100)
		l, t := cx-pw/2, cy-ph/2
		r, b := l+pw, t+ph
		fold := max(4, pw/3)
		oldP, _, _ := selectObject.Call(dc, fgPen)
		moveToEx.Call(dc, uintptr(l), uintptr(t), 0)
		lineTo.Call(dc, uintptr(r-fold), uintptr(t))
		lineTo.Call(dc, uintptr(r), uintptr(t+fold))
		lineTo.Call(dc, uintptr(r), uintptr(b))
		lineTo.Call(dc, uintptr(l), uintptr(b))
		lineTo.Call(dc, uintptr(l), uintptr(t))
		moveToEx.Call(dc, uintptr(r-fold), uintptr(t), 0)
		lineTo.Call(dc, uintptr(r-fold), uintptr(t+fold))
		lineTo.Call(dc, uintptr(r), uintptr(t+fold))
		selectObject.Call(dc, oldP)

	default:
		// Crisp 3-line text document glyph
		lw := max(12, tw*44/100)
		lx := cx - lw/2
		gap := max(4, th/7)
		drawLine(dc, lx, cy-gap, lx+lw, cy-gap, fgPen)
		drawLine(dc, lx, cy, lx+lw, cy, fgPen)
		drawLine(dc, lx, cy+gap, lx+lw*2/3, cy+gap, fgPen)
	}
}

func (p *windowsHistoryPanel) drawItem(item *drawItemInfo) bool {
	if item.ControlID == listID {
		return p.drawHistoryRow(item)
	}
	if item.ControlID >= tabAllID && item.ControlID <= tabFileID {
		return p.drawSegmentedTab(item)
	}
	switch item.ControlID {
	case contextActionID:
		return p.drawPillButton(item, p.contextLabel, p.appearance.surfaceBrush)
	case connToggleID:
		title := readText(p.connButton)
		return p.drawPillButton(item, title, p.appearance.backgroundBrush)
	case moreMenuID:
		return p.drawPillButton(item, "更多 ▾", p.appearance.backgroundBrush)
	}
	return false
}

func (p *windowsHistoryPanel) drawHistoryRow(item *drawItemInfo) bool {
	rw := int(item.Rect.Right - item.Rect.Left)
	rh := int(item.Rect.Bottom - item.Rect.Top)
	if rw <= 0 || rh <= 0 {
		return true
	}

	// Double-buffer each row for zero flicker while hovering/scrolling
	memDC, _, _ := createCompatibleDC.Call(item.DC)
	memBmp, _, _ := createCompatibleBitmap.Call(item.DC, uintptr(rw), uintptr(rh))
	dc := item.DC
	localRect := item.Rect
	useMem := memDC != 0 && memBmp != 0
	var oldBmp uintptr
	if useMem {
		oldBmp, _, _ = selectObject.Call(memDC, memBmp)
		dc = memDC
		localRect = screenRect{Left: 0, Top: 0, Right: int32(rw), Bottom: int32(rh)}
	}

	fillRect.Call(dc, uintptr(unsafe.Pointer(&localRect)), p.appearance.backgroundBrush)

	if item.ItemID != ^uint32(0) && int(item.ItemID) < len(p.visible) {
		idx := int(item.ItemID)
		entry := p.visible[idx]
		kind := ClassifyItem(entry)
		colors := p.appearance.colors
		selected := item.ItemState&ownerDrawSelected != 0

		if selected {
			selRect := screenRect{
				Left:   localRect.Left + int32(p.s(8)),
				Top:    localRect.Top + int32(p.s(2)),
				Right:  localRect.Right - int32(p.s(8)),
				Bottom: localRect.Bottom - int32(p.s(2)),
			}
			drawRounded(dc, selRect, p.appearance.selectedBrush, p.appearance.selectedBdrPen, uintptr(p.s(14)))
		}

		// Left 36x36 rounded visual tile (thumbnail or vector icon)
		tileSz := p.s(36)
		tileX := int(localRect.Left) + p.s(16)
		tileY := int(localRect.Top) + (rh-tileSz)/2
		var thumbBmp uintptr
		if kind == VisualKindImage && entry.ImagePath != "" {
			thumbBmp = p.requestThumbnail(entry.ImagePath, tileSz)
		}
		p.drawKindTile(dc, screenRect{
			Left: int32(tileX), Top: int32(tileY),
			Right: int32(tileX + tileSz), Bottom: int32(tileY + tileSz),
		}, kind, thumbBmp)

		// Title & Metadata
		textLeft := tileX + tileSz + p.s(10)
		textRight := int(localRect.Right) - p.s(16)
		if idx < 9 {
			textRight -= p.s(24)
		}

		titleColor := colors.text
		if selected {
			titleColor = colors.selectedText
		}
		titleRect := screenRect{
			Left:   int32(textLeft),
			Top:    localRect.Top + int32(p.s(7)),
			Right:  int32(textRight),
			Bottom: localRect.Top + int32(p.s(25)),
		}
		drawPanelText(dc, ItemDisplayTitle(entry, kind), titleRect, titleColor, p.appearance.titleFont, textSingleLine|textAlignLeft|textAlignVCenter|textEndEllipsis|textNoPrefix)

		metaRect := screenRect{
			Left:   int32(textLeft),
			Top:    localRect.Top + int32(p.s(26)),
			Right:  int32(textRight),
			Bottom: localRect.Top + int32(p.s(43)),
		}
		drawPanelText(dc, ItemRowMeta(entry, kind), metaRect, colors.muted, p.appearance.metaFont, textSingleLine|textAlignLeft|textAlignVCenter|textEndEllipsis|textNoPrefix)

		if idx < 9 {
			scRect := screenRect{
				Left:   int32(textRight + p.s(2)),
				Top:    localRect.Top,
				Right:  localRect.Right - int32(p.s(14)),
				Bottom: localRect.Bottom,
			}
			drawPanelText(dc, fmt.Sprintf("^%d", idx+1), scRect, colors.tertiary, p.appearance.shortcutFont, textSingleLine|textAlignRight|textAlignVCenter|textNoPrefix)
		}
	}

	if useMem {
		bitBlt.Call(item.DC, uintptr(item.Rect.Left), uintptr(item.Rect.Top), uintptr(rw), uintptr(rh), memDC, 0, 0, srcCopyROP)
		selectObject.Call(memDC, oldBmp)
		deleteObject.Call(memBmp)
		deleteDC.Call(memDC)
	} else {
		if memBmp != 0 {
			deleteObject.Call(memBmp)
		}
		if memDC != 0 {
			deleteDC.Call(memDC)
		}
	}
	return true
}

func (p *windowsHistoryPanel) drawSegmentedTab(item *drawItemInfo) bool {
	tabIdx := int(item.ControlID - tabAllID)
	labels := [4]string{"全部", "文本", "图片", "文件"}
	if tabIdx < 0 || tabIdx >= len(labels) {
		return false
	}
	fillRect.Call(item.DC, uintptr(unsafe.Pointer(&item.Rect)), p.appearance.trackBrush)

	active := tabIdx == p.selectedTab
	hovered := p.hoverButton == item.Control
	colors := p.appearance.colors
	rect := item.Rect
	rect.Left++
	rect.Top++
	rect.Right--
	rect.Bottom--

	if active {
		drawRounded(item.DC, rect, p.appearance.surfaceBrush, p.appearance.borderPen, uintptr(p.s(10)))
		drawPanelText(item.DC, labels[tabIdx], rect, colors.text, p.appearance.titleFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)
	} else {
		if hovered {
			nullPen, _, _ := getStockObject.Call(8)
			drawRounded(item.DC, rect, p.appearance.hoverBrush, nullPen, uintptr(p.s(10)))
		}
		textCol := colors.muted
		if hovered {
			textCol = colors.text
		}
		drawPanelText(item.DC, labels[tabIdx], rect, textCol, p.appearance.buttonFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)
	}
	return true
}

func (p *windowsHistoryPanel) drawPillButton(item *drawItemInfo, title string, parentBgBrush uintptr) bool {
	fillRect.Call(item.DC, uintptr(unsafe.Pointer(&item.Rect)), parentBgBrush)
	colors := p.appearance.colors
	brush, color, pen := p.appearance.buttonBrush, colors.buttonText, p.appearance.borderPen
	switch {
	case item.ItemState&ownerDrawDisabled != 0:
		color = colors.disabled
	case item.ItemState&ownerDrawSelected != 0:
		brush = p.appearance.pressedBrush
	case p.hoverButton == item.Control:
		brush = p.appearance.hoverBrush
	}
	if item.ItemState&ownerDrawFocus != 0 && item.ItemState&ownerDrawDisabled == 0 {
		pen = p.appearance.accentPen
	}
	rect := item.Rect
	rect.Right--
	rect.Bottom--
	drawRounded(item.DC, rect, brush, pen, uintptr(p.s(10)))
	drawPanelText(item.DC, title, rect, color, p.appearance.buttonFont, textSingleLine|textAlignCenter|textAlignVCenter|textNoPrefix)
	return true
}

func historyButtonProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	p := currentPanel
	if p == nil {
		result, _, _ := defaultWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
		return result
	}
	if message == wmMouseMove {
		if p.hoverButton != hwnd {
			previous := p.hoverButton
			p.hoverButton = hwnd
			if previous != 0 {
				invalidateRect.Call(previous, 0, 0)
			}
			invalidateRect.Call(hwnd, 0, 0)
		}
		tracking := mouseTrackingInfo{Size: uint32(unsafe.Sizeof(mouseTrackingInfo{})), Flags: trackMouseLeave, Window: hwnd}
		trackMouseEvent.Call(uintptr(unsafe.Pointer(&tracking)))
	} else if message == wmMouseLeave && p.hoverButton == hwnd {
		p.hoverButton = 0
		invalidateRect.Call(hwnd, 0, 0)
	}
	if previous := p.oldButtonProcs[hwnd]; previous != 0 {
		result, _, _ := callWindowProc.Call(previous, hwnd, uintptr(message), wParam, lParam)
		return result
	}
	result, _, _ := defaultWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}
