package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/engigu/baihu-panel/internal/constant"
)

const (
	githubApiLatestUrl = "https://api.github.com/repos/engigu/baihu-panel/releases/latest"

	mbOK              = 0x00000000
	mbOKCancel        = 0x00000001
	mbYesNo           = 0x00000004
	mbIconInformation = 0x00000040
	mbIconQuestion    = 0x00000020
	mbIconWarning     = 0x00000030
	mbIconError       = 0x00000010
	idOK              = 1
	idCancel          = 2
	idYes             = 6
	idNo              = 7

	niifInfo = 0x00000001
	nifInfo  = 0x00000010

	// 窗口与控件样式常量
	wsCaption        = 0x00C00000
	wsSysMenu        = 0x00080000
	wsVisible        = 0x10000000
	wsChild          = 0x40000000
	wsTabStop        = 0x00010000
	wsVScroll        = 0x00200000
	wsExTopmost      = 0x00000008
	esMultiline      = 0x0004
	esAutoVScroll    = 0x0040
	esReadOnly       = 0x0800
	bsOwnerDraw      = 0x000B
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmSetCursor      = 0x0020
	wmSetFont        = 0x0030
	wmDrawItem       = 0x002B
	wmCtlColorStatic = 0x0138
	wmMouseMove      = 0x0200
	wmMouseLeave     = 0x02A3
	dmGetDefID       = 0x0400
	dcHasDefID       = 0x534B
	emSetSel         = 0x00B1
	emSetMargins     = 0x00D3
	ecLeftMargin     = 0x0001
	ecRightMargin    = 0x0002
	swShow           = 5
	smCxScreen       = 0
	smCyScreen       = 1
	bkTransparent    = 1
	bkOpaque         = 2
	odsSelected      = 0x0001
	odsFocus         = 0x0010
	dtCenter         = 0x0001
	dtVCenter        = 0x0004
	dtSingleLine     = 0x0020
	psSolid          = 0
	gwlpWndProc      = -4
	tmeLeave         = 0x00000002
	idcHand          = 32649
	dwmwaCaptionColor = 35
)

var (
	gdi32                = syscall.NewLazyDLL("gdi32.dll")
	dwmapi               = syscall.NewLazyDLL("dwmapi.dll")
	messageBox           = user32.NewProc("MessageBoxW")
	getSystemMetrics     = user32.NewProc("GetSystemMetrics")
	adjustWindowRectEx   = user32.NewProc("AdjustWindowRectEx")
	showWindow           = user32.NewProc("ShowWindow")
	updateWindow         = user32.NewProc("UpdateWindow")
	sendMessage          = user32.NewProc("SendMessageW")
	setFocus             = user32.NewProc("SetFocus")
	isDialogMessage      = user32.NewProc("IsDialogMessageW")
	beginPaint           = user32.NewProc("BeginPaint")
	endPaint             = user32.NewProc("EndPaint")
	fillRect             = user32.NewProc("FillRect")
	drawTextW            = user32.NewProc("DrawTextW")
	drawFocusRect        = user32.NewProc("DrawFocusRect")
	invalidateRect       = user32.NewProc("InvalidateRect")
	getClientRect        = user32.NewProc("GetClientRect")
	setWindowLongPtrW    = user32.NewProc("SetWindowLongPtrW")
	callWindowProcW      = user32.NewProc("CallWindowProcW")
	trackMouseEvent      = user32.NewProc("TrackMouseEvent")
	loadCursorW          = user32.NewProc("LoadCursorW")
	setCursor            = user32.NewProc("SetCursor")
	createFont           = gdi32.NewProc("CreateFontW")
	createSolidBrush     = gdi32.NewProc("CreateSolidBrush")
	createPen            = gdi32.NewProc("CreatePen")
	selectObject         = gdi32.NewProc("SelectObject")
	roundRect            = gdi32.NewProc("RoundRect")
	moveToEx             = gdi32.NewProc("MoveToEx")
	lineTo               = gdi32.NewProc("LineTo")
	deleteObject         = gdi32.NewProc("DeleteObject")
	setBkMode            = gdi32.NewProc("SetBkMode")
	setBkColor           = gdi32.NewProc("SetBkColor")
	setTextColor         = gdi32.NewProc("SetTextColor")
	dwmSetWindowAttr     = dwmapi.NewProc("DwmSetWindowAttribute")

	isDownloadingUpdate = false
	hasNewVersion       = false
	latestReleaseInfo   *githubRelease
	latestAssetInfo     *githubAsset

	updateDlgOnce      sync.Once
	updateDlgHwnd      syscall.Handle
	updateEditHwnd     syscall.Handle
	updateDlgResult    uint32
	updateCurrVer      string
	updateNewVer       string
	updateEditBgBrush  uintptr
	updateWinBgBrush   uintptr
	updateFooterBrush  uintptr
	updateBadgeFont    uintptr
	updateBtnFont      uintptr
	updateOrigBtnProc  uintptr
	updateBtnHoverHwnd syscall.Handle
	updateBtnSubclass  = syscall.NewCallback(modernBtnProc)
)

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type paintStruct struct {
	Hdc         syscall.Handle
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	_          uint32
	HwndItem   syscall.Handle
	Hdc        syscall.Handle
	RcItem     rect
	ItemData   uintptr
}

type trackMouseEventStruct struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   syscall.Handle
	DwHoverTime uint32
	_           uint32
}

func rgb(r, g, b uint8) uintptr {
	return uintptr(uint32(r) | (uint32(g) << 8) | (uint32(b) << 16))
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Name    string        `json:"name"`
	Body    string        `json:"body"`
	Assets  []githubAsset `json:"assets"`
}

// showMessage 弹出 Windows 原生消息弹窗
func showMessage(title, text string, style uint32) uint32 {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	mPtr, _ := syscall.UTF16PtrFromString(text)
	ret, _, _ := messageBox.Call(uintptr(hwnd), uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), uintptr(style))
	return uint32(ret)
}

func modernBtnProc(hBtn syscall.Handle, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmMouseMove:
		if updateBtnHoverHwnd != hBtn {
			updateBtnHoverHwnd = hBtn
			tme := trackMouseEventStruct{
				CbSize:    uint32(unsafe.Sizeof(trackMouseEventStruct{})),
				DwFlags:   tmeLeave,
				HwndTrack: hBtn,
			}
			trackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			invalidateRect.Call(uintptr(hBtn), 0, 0)
		}
	case wmMouseLeave:
		if updateBtnHoverHwnd == hBtn {
			updateBtnHoverHwnd = 0
			invalidateRect.Call(uintptr(hBtn), 0, 0)
		}
	case wmSetCursor:
		hCur, _, _ := loadCursorW.Call(0, idcHand)
		if hCur != 0 {
			setCursor.Call(hCur)
			return 1
		}
	}
	ret, _, _ := callWindowProcW.Call(updateOrigBtnProc, uintptr(hBtn), uintptr(msg), wparam, lparam)
	return ret
}

func drawRoundBox(hdc uintptr, rc rect, radius int32, bgColor, borderColor uintptr) {
	brush, _, _ := createSolidBrush.Call(bgColor)
	pen, _, _ := createPen.Call(psSolid, 1, borderColor)
	oldBrush, _, _ := selectObject.Call(hdc, brush)
	oldPen, _, _ := selectObject.Call(hdc, pen)
	roundRect.Call(hdc, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom), uintptr(radius), uintptr(radius))
	selectObject.Call(hdc, oldBrush)
	selectObject.Call(hdc, oldPen)
	deleteObject.Call(brush)
	deleteObject.Call(pen)
}

func drawCenteredText(hdc uintptr, text string, rc rect, color uintptr) {
	ptr, _ := syscall.UTF16PtrFromString(text)
	setBkMode.Call(hdc, bkTransparent)
	setTextColor.Call(hdc, color)
	drawTextW.Call(hdc, uintptr(unsafe.Pointer(ptr)), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine)
}

func drawModernButton(dis *drawItemStruct) {
	hdc := uintptr(dis.Hdc)
	rc := dis.RcItem
	isPrimary := dis.CtlID == idYes
	isPressed := (dis.ItemState & odsSelected) != 0
	isHover := dis.HwndItem == updateBtnHoverHwnd
	hasFocus := (dis.ItemState & odsFocus) != 0

	// 先用底部栏背景填充四角，避免圆角外露底色杂色
	if updateFooterBrush != 0 {
		fillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), updateFooterBrush)
	}

	var bgColor, borderColor, textColor uintptr
	var label string
	if isPrimary {
		label = "立即升级"
		textColor = rgb(255, 255, 255)
		if isPressed {
			bgColor = rgb(0, 76, 151)
		} else if isHover {
			bgColor = rgb(21, 115, 198)
		} else {
			bgColor = rgb(0, 103, 192)
		}
		borderColor = bgColor
	} else {
		label = "暂不升级"
		textColor = rgb(51, 65, 85)
		if isPressed {
			bgColor = rgb(226, 232, 240)
			borderColor = rgb(148, 163, 184)
		} else if isHover {
			bgColor = rgb(241, 245, 249)
			borderColor = rgb(148, 163, 184)
		} else {
			bgColor = rgb(255, 255, 255)
			borderColor = rgb(203, 213, 225)
		}
	}

	drawRoundBox(hdc, rc, 10, bgColor, borderColor)

	if updateBtnFont != 0 {
		oldFont, _, _ := selectObject.Call(hdc, updateBtnFont)
		drawCenteredText(hdc, label, rc, textColor)
		selectObject.Call(hdc, oldFont)
	} else {
		drawCenteredText(hdc, label, rc, textColor)
	}

	if hasFocus {
		focusRc := rect{rc.Left + 3, rc.Top + 3, rc.Right - 3, rc.Bottom - 3}
		drawFocusRect.Call(hdc, uintptr(unsafe.Pointer(&focusRc)))
	}
}

func updateDlgWndProc(hDlg syscall.Handle, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := beginPaint.Call(uintptr(hDlg), uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			var clientRc rect
			getClientRect.Call(uintptr(hDlg), uintptr(unsafe.Pointer(&clientRc)))
			if updateWinBgBrush != 0 {
				fillRect.Call(hdc, uintptr(unsafe.Pointer(&clientRc)), updateWinBgBrush)
			}

			// 底部操作栏区域 (#F8FAFC) 与顶部 1px 分割线 (#E2E8F0)
			footerY := clientRc.Bottom - 64
			footerRc := rect{0, footerY, clientRc.Right, clientRc.Bottom}
			if updateFooterBrush != 0 {
				fillRect.Call(hdc, uintptr(unsafe.Pointer(&footerRc)), updateFooterBrush)
			}
			linePen, _, _ := createPen.Call(psSolid, 1, rgb(226, 232, 240))
			oldPen, _, _ := selectObject.Call(hdc, linePen)
			moveToEx.Call(hdc, 0, uintptr(footerY), 0)
			lineTo.Call(hdc, uintptr(clientRc.Right), uintptr(footerY))
			selectObject.Call(hdc, oldPen)
			deleteObject.Call(linePen)

			// 版本对比胶囊徽章
			var oldFont uintptr
			if updateBadgeFont != 0 {
				oldFont, _, _ = selectObject.Call(hdc, updateBadgeFont)
			}
			currLabel := fmt.Sprintf("当前 %s", updateCurrVer)
			newLabel := fmt.Sprintf("最新 %s", updateNewVer)
			currW := int32(len(currLabel)*8 + 22)
			if currW < 96 {
				currW = 96
			}
			newW := int32(len(newLabel)*8 + 22)
			if newW < 96 {
				newW = 96
			}
			badgeTop := int32(54)
			badgeBot := int32(78)
			currRc := rect{24, badgeTop, 24 + currW, badgeBot}
			drawRoundBox(hdc, currRc, 12, rgb(241, 245, 249), rgb(226, 232, 240))
			drawCenteredText(hdc, currLabel, currRc, rgb(71, 85, 105))

			arrowRc := rect{currRc.Right + 6, badgeTop, currRc.Right + 28, badgeBot}
			drawCenteredText(hdc, "→", arrowRc, rgb(148, 163, 184))

			newRc := rect{arrowRc.Right + 6, badgeTop, arrowRc.Right + 6 + newW, badgeBot}
			drawRoundBox(hdc, newRc, 12, rgb(239, 246, 255), rgb(191, 219, 254))
			drawCenteredText(hdc, newLabel, newRc, rgb(29, 78, 216))
			if oldFont != 0 {
				selectObject.Call(hdc, oldFont)
			}

			// 更新日志圆角卡片容器 (#F8FAFC + 1px #E2E8F0)
			cardRc := rect{24, 114, clientRc.Right - 24, footerY - 16}
			drawRoundBox(hdc, cardRc, 10, rgb(248, 250, 252), rgb(226, 232, 240))

			endPaint.Call(uintptr(hDlg), uintptr(unsafe.Pointer(&ps)))
			return 0
		}
	case wmDrawItem:
		if lparam != 0 {
			dis := (*drawItemStruct)(unsafe.Pointer(lparam))
			drawModernButton(dis)
			return 1
		}
	case wmCtlColorStatic:
		if lparam == uintptr(updateEditHwnd) && updateEditHwnd != 0 {
			setBkMode.Call(wparam, bkOpaque)
			setBkColor.Call(wparam, rgb(248, 250, 252))
			setTextColor.Call(wparam, rgb(51, 65, 85))
			if updateEditBgBrush != 0 {
				return updateEditBgBrush
			}
		} else {
			setBkMode.Call(wparam, bkTransparent)
			if lparam != 0 {
				var rc rect
				getClientRect.Call(lparam, uintptr(unsafe.Pointer(&rc)))
				// 底部提示文本位于 footer 区域内，其它标签位于白色主区域
				if rc.Right < 300 {
					setTextColor.Call(wparam, rgb(100, 116, 139))
					if updateFooterBrush != 0 {
						return updateFooterBrush
					}
				}
			}
			setTextColor.Call(wparam, rgb(15, 23, 42))
			if updateWinBgBrush != 0 {
				return updateWinBgBrush
			}
		}
	case dmGetDefID:
		return uintptr((dcHasDefID << 16) | idYes)
	case wmCommand:
		id := uint32(wparam & 0xFFFF)
		if id == idYes || id == idNo || id == idCancel {
			updateDlgResult = id
			destroyWindow.Call(uintptr(hDlg))
			return 0
		}
	case wmClose:
		updateDlgResult = idNo
		destroyWindow.Call(uintptr(hDlg))
		return 0
	case wmDestroy:
		postQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := defWindowProc.Call(uintptr(hDlg), uintptr(msg), wparam, lparam)
	return ret
}

// formatChangelogForDisplay 将 GitHub Release 的 Markdown 日志整理为适合纯文本文本框阅读的格式
func formatChangelogForDisplay(raw string) string {
	text := strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n")
	if text == "" {
		return "暂无详细更新说明。"
	}

	lines := strings.Split(text, "\n")
	var out []string
	blankCount := 0

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// 过滤纯分隔线，用空行代替
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			if len(out) > 0 && blankCount == 0 {
				out = append(out, "")
				blankCount++
			}
			continue
		}

		// 处理引用前缀
		for strings.HasPrefix(trimmed, ">") {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
		}

		// 处理 Markdown 标题
		isHeading := false
		for _, prefix := range []string{"#### ", "### ", "## ", "# "} {
			if strings.HasPrefix(trimmed, prefix) {
				trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
				isHeading = true
				break
			}
		}

		// 处理无序列表前缀
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			trimmed = "• " + strings.TrimSpace(trimmed[2:])
		}

		// 清理加粗和行内代码标记
		trimmed = strings.ReplaceAll(trimmed, "**", "")
		trimmed = strings.ReplaceAll(trimmed, "`", "")

		// 将 [文本](url) 转为 文本: url
		for {
			start := strings.Index(trimmed, "[")
			mid := -1
			if start >= 0 {
				mid = strings.Index(trimmed[start:], "](")
			}
			if start < 0 || mid < 0 {
				break
			}
			mid += start
			end := strings.Index(trimmed[mid+2:], ")")
			if end < 0 {
				break
			}
			end += mid + 2
			label := trimmed[start+1 : mid]
			url := trimmed[mid+2 : end]
			trimmed = trimmed[:start] + label + ": " + url + trimmed[end+1:]
		}

		if trimmed == "" {
			if len(out) > 0 && blankCount == 0 {
				out = append(out, "")
				blankCount++
			}
			continue
		}

		if isHeading && len(out) > 0 && blankCount == 0 {
			out = append(out, "")
		}
		out = append(out, trimmed)
		blankCount = 0
	}

	result := strings.TrimSpace(strings.Join(out, "\n"))
	if result == "" {
		return "暂无详细更新说明。"
	}
	return strings.ReplaceAll(result, "\n", "\r\n")
}

// showUpdateDialog 弹出带现代风格卡片与圆角按钮的更新确认窗口
func showUpdateDialog(currVer, newVer, changelog string) bool {
	if updateDlgHwnd != 0 {
		setForegroundWindow.Call(uintptr(updateDlgHwnd))
		return false
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	updateCurrVer = currVer
	updateNewVer = newVer
	updateBtnHoverHwnd = 0

	updateWinBgBrush, _, _ = createSolidBrush.Call(rgb(255, 255, 255))
	updateEditBgBrush, _, _ = createSolidBrush.Call(rgb(248, 250, 252))
	updateFooterBrush, _, _ = createSolidBrush.Call(rgb(248, 250, 252))
	defer func() {
		for _, b := range []uintptr{updateWinBgBrush, updateEditBgBrush, updateFooterBrush} {
			if b != 0 {
				deleteObject.Call(b)
			}
		}
		updateWinBgBrush = 0
		updateEditBgBrush = 0
		updateFooterBrush = 0
	}()

	className, _ := syscall.UTF16PtrFromString("BaihuUpdateDialogClass")
	updateDlgOnce.Do(func() {
		var wc wndClassEx
		wc.Size = uint32(unsafe.Sizeof(wc))
		wc.WndProc = syscall.NewCallback(updateDlgWndProc)
		wc.ClassName = className
		wc.Background = 0
		wc.Icon = nid.Icon
		wc.IconSm = nid.Icon
		registerClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	})

	const (
		clientW  = 580
		clientH  = 480
		marginX  = 24
		contentW = clientW - marginX*2
	)

	style := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsVisible)
	exStyle := uintptr(wsExTopmost)
	rc := rect{Left: 0, Top: 0, Right: clientW, Bottom: clientH}
	adjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), style, 0, exStyle)

	dlgW := uintptr(rc.Right - rc.Left)
	dlgH := uintptr(rc.Bottom - rc.Top)
	screenW, _, _ := getSystemMetrics.Call(smCxScreen)
	screenH, _, _ := getSystemMetrics.Call(smCyScreen)
	posX := (screenW - dlgW) / 2
	posY := (screenH - dlgH) / 2

	titlePtr, _ := syscall.UTF16PtrFromString(fmt.Sprintf("发现新版本 %s", newVer))
	hDlgRet, _, _ := createWindowEx.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		style,
		posX, posY, dlgW, dlgH,
		0, 0, 0, 0,
	)
	if hDlgRet == 0 {
		return false
	}
	hDlg := syscall.Handle(hDlgRet)
	updateDlgHwnd = hDlg
	updateDlgResult = idNo
	defer func() {
		updateDlgHwnd = 0
		updateEditHwnd = 0
		updateBtnHoverHwnd = 0
		trimWorkingSet()
	}()

	// Windows 11 标题栏设为纯白，与内容区融为一体（不支持的系统自动忽略）
	if dwmSetWindowAttr.Find() == nil {
		captionColor := uint32(rgb(255, 255, 255))
		dwmSetWindowAttr.Call(uintptr(hDlg), dwmwaCaptionColor, uintptr(unsafe.Pointer(&captionColor)), 4)
	}

	fontName, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	createUIFont := func(height int32, weight uintptr) uintptr {
		h, _, _ := createFont.Call(
			uintptr(^uint32(height-1)+1),
			0, 0, 0,
			weight,
			0, 0, 0,
			1, // DEFAULT_CHARSET
			0, 0,
			5, // CLEARTYPE_QUALITY
			0,
			uintptr(unsafe.Pointer(fontName)),
		)
		return h
	}

	hTitleFont := createUIFont(20, 600)
	if hTitleFont != 0 {
		defer deleteObject.Call(hTitleFont)
	}
	hSubTitleFont := createUIFont(14, 600)
	if hSubTitleFont != 0 {
		defer deleteObject.Call(hSubTitleFont)
	}
	hBodyFont := createUIFont(14, 400)
	if hBodyFont != 0 {
		defer deleteObject.Call(hBodyFont)
	}
	updateBadgeFont = createUIFont(13, 600)
	if updateBadgeFont != 0 {
		defer deleteObject.Call(updateBadgeFont)
		defer func() { updateBadgeFont = 0 }()
	}
	updateBtnFont = hSubTitleFont
	defer func() { updateBtnFont = 0 }()

	staticClass, _ := syscall.UTF16PtrFromString("STATIC")
	editClass, _ := syscall.UTF16PtrFromString("EDIT")
	btnClass, _ := syscall.UTF16PtrFromString("BUTTON")

	mainTitlePtr, _ := syscall.UTF16PtrFromString(fmt.Sprintf("发现白虎面板新版本 %s", newVer))
	hMainTitle, _, _ := createWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(staticClass)),
		uintptr(unsafe.Pointer(mainTitlePtr)),
		wsChild|wsVisible,
		marginX, 18, contentW, 30,
		uintptr(hDlg), 0, 0, 0,
	)

	logLabelPtr, _ := syscall.UTF16PtrFromString("更新内容")
	hLogLabel, _, _ := createWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(staticClass)),
		uintptr(unsafe.Pointer(logLabelPtr)),
		wsChild|wsVisible,
		marginX, 88, contentW, 22,
		uintptr(hDlg), 0, 0, 0,
	)

	normalizedLog := formatChangelogForDisplay(changelog)
	logPtr, _ := syscall.UTF16PtrFromString(normalizedLog)
	// 卡片区域为 (24, 114) 到 (556, 400)，EDIT 控件内缩避开圆角边框
	hEdit, _, _ := createWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(editClass)),
		uintptr(unsafe.Pointer(logPtr)),
		wsChild|wsVisible|wsVScroll|wsTabStop|esMultiline|esAutoVScroll|esReadOnly,
		marginX+6, 122, contentW-12, 270,
		uintptr(hDlg), 100, 0, 0,
	)
	updateEditHwnd = syscall.Handle(hEdit)

	const (
		btnW   = 104
		btnH   = 34
		btnGap = 10
		btnY   = clientH - 64 + (64-btnH)/2
	)
	btnNoX := clientW - marginX - btnW
	btnYesX := btnNoX - btnGap - btnW

	askPtr, _ := syscall.UTF16PtrFromString("是否立即下载并安装更新？")
	hAsk, _, _ := createWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(staticClass)),
		uintptr(unsafe.Pointer(askPtr)),
		wsChild|wsVisible,
		marginX, btnY+7, uintptr(btnYesX-marginX-12), 22,
		uintptr(hDlg), 0, 0, 0,
	)

	yesPtr, _ := syscall.UTF16PtrFromString("立即升级(&Y)")
	hBtnYes, _, _ := createWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(btnClass)),
		uintptr(unsafe.Pointer(yesPtr)),
		wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		uintptr(btnYesX), btnY, btnW, btnH,
		uintptr(hDlg), idYes, 0, 0,
	)

	noPtr, _ := syscall.UTF16PtrFromString("暂不升级(&N)")
	hBtnNo, _, _ := createWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(btnClass)),
		uintptr(unsafe.Pointer(noPtr)),
		wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		uintptr(btnNoX), btnY, btnW, btnH,
		uintptr(hDlg), idNo, 0, 0,
	)

	// 为按钮挂载悬停与手型光标子类
	if hBtnYes != 0 {
		orig, _, _ := setWindowLongPtrW.Call(hBtnYes, ^uintptr(3), updateBtnSubclass) // GWLP_WNDPROC = -4
		if orig != 0 {
			updateOrigBtnProc = orig
		}
	}
	if hBtnNo != 0 {
		setWindowLongPtrW.Call(hBtnNo, ^uintptr(3), updateBtnSubclass)
	}

	if hTitleFont != 0 {
		sendMessage.Call(hMainTitle, wmSetFont, hTitleFont, 1)
	}
	if hSubTitleFont != 0 {
		sendMessage.Call(hLogLabel, wmSetFont, hSubTitleFont, 1)
	}
	if hBodyFont != 0 {
		for _, ctrl := range []uintptr{hEdit, hAsk} {
			sendMessage.Call(ctrl, wmSetFont, hBodyFont, 1)
		}
	}

	// 设置日志框左右内边距并取消默认全文高亮选中，将焦点置于“立即升级”按钮
	sendMessage.Call(hEdit, emSetMargins, ecLeftMargin|ecRightMargin, (8<<16)|8)
	sendMessage.Call(hEdit, emSetSel, 0, 0)
	setFocus.Call(hBtnYes)

	showWindow.Call(uintptr(hDlg), swShow)
	updateWindow.Call(uintptr(hDlg))
	setForegroundWindow.Call(uintptr(hDlg))

	var msg struct {
		Hwnd    syscall.Handle
		Message uint32
		Wparam  uintptr
		Lparam  uintptr
		Time    uint32
		Pt      point
	}
	for {
		ret, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		if isDlg, _, _ := isDialogMessage.Call(uintptr(hDlg), uintptr(unsafe.Pointer(&msg))); isDlg == 0 {
			translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}

	return updateDlgResult == idYes
}

// showBalloonNotification 弹出 Windows 任务栏原生托盘气球通知
func showBalloonNotification(title, msg string) {
	if hwnd == 0 {
		return
	}
	nidCopy := nid
	nidCopy.Flags |= nifInfo
	copy(nidCopy.InfoTitle[:], syscall.StringToUTF16(title))
	copy(nidCopy.Info[:], syscall.StringToUTF16(msg))
	nidCopy.InfoFlags = niifInfo
	shellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nidCopy)))
}

var (
	cachedVersion     string
	cachedVersionOnce sync.Once
)

// getCurrentVersion 获取当前本地程序版本
func getCurrentVersion() string {
	if constant.Version != "" && constant.Version != "dev" && constant.Version != "unknown" {
		return constant.Version
	}

	cachedVersionOnce.Do(func() {
		// 若未注入版本号，尝试从同目录 baihu.exe version 获取
		exePath, err := os.Executable()
		if err == nil {
			dir := filepath.Dir(exePath)
			baihuExe := filepath.Join(dir, "baihu.exe")
			cmd := silentCmd(baihuExe, "version")
			if out, err := cmd.Output(); err == nil {
				fields := strings.Fields(string(out))
				if len(fields) >= 2 {
					cachedVersion = fields[1]
					return
				}
			}
		}
		cachedVersion = "v1.0.0"
	})

	if cachedVersion != "" {
		return cachedVersion
	}
	return "v1.0.0"
}

// compareVersions 比较两个语义化版本号 (例如 v1.1.23 与 v1.3.0)
// 返回 1: v1 > v2; 0: v1 == v2; -1: v1 < v2
func compareVersions(v1, v2 string) int {
	clean1 := strings.TrimPrefix(strings.TrimSpace(v1), "v")
	clean2 := strings.TrimPrefix(strings.TrimSpace(v2), "v")

	parts1 := strings.Split(clean1, ".")
	parts2 := strings.Split(clean2, ".")

	maxLen := len(parts1)
	if len(parts2) > maxLen {
		maxLen = len(parts2)
	}

	for i := 0; i < maxLen; i++ {
		var n1, n2 int
		if i < len(parts1) {
			n1, _ = strconv.Atoi(parts1[i])
		}
		if i < len(parts2) {
			n2, _ = strconv.Atoi(parts2[i])
		}
		if n1 > n2 {
			return 1
		}
		if n1 < n2 {
			return -1
		}
	}
	return 0
}

// checkLatestRelease 从 GitHub API 检查最新 Release
func checkLatestRelease() (*githubRelease, *githubAsset, bool, error) {
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	apiCandidates := []string{
		githubApiLatestUrl,
		"https://gh-proxy.com/" + githubApiLatestUrl,
		"https://ghproxy.net/" + githubApiLatestUrl,
	}

	var resp *http.Response
	var lastErr error

	for _, targetUrl := range apiCandidates {
		req, err := http.NewRequest("GET", targetUrl, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "baihu-panel-tray")

		r, err := client.Do(req)
		if err == nil && r.StatusCode == http.StatusOK {
			resp = r
			break
		}
		if r != nil {
			r.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", r.StatusCode)
		} else {
			lastErr = err
		}
	}

	if resp == nil {
		return nil, nil, false, fmt.Errorf("无法连接 GitHub API: %w", lastErr)
	}
	defer resp.Body.Close()

	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, nil, false, err
	}

	currVer := getCurrentVersion()
	hasUpdate := compareVersions(release.TagName, currVer) > 0

	// 查找 Windows 安装包 asset (如 BaihuPanel-Setup-v1.3.0-windows-amd64.exe)
	var installerAsset *githubAsset
	for i := range release.Assets {
		name := strings.ToLower(release.Assets[i].Name)
		if strings.HasSuffix(name, ".exe") && (strings.Contains(name, "setup") || strings.Contains(name, "windows")) {
			installerAsset = &release.Assets[i]
			break
		}
	}

	// 兜底拼接标准 Release URL
	if installerAsset == nil && release.TagName != "" {
		fallbackName := fmt.Sprintf("BaihuPanel-Setup-%s-windows-amd64.exe", release.TagName)
		fallbackUrl := fmt.Sprintf("https://github.com/engigu/baihu-panel/releases/download/%s/%s", release.TagName, fallbackName)
		installerAsset = &githubAsset{
			Name:               fallbackName,
			BrowserDownloadURL: fallbackUrl,
		}
	}

	return &release, installerAsset, hasUpdate, nil
}

// downloadWithMirrors 下载文件，支持多个国内镜像加速容灾
func downloadWithMirrors(rawUrl, destPath string) error {
	mirrors := []string{
		"https://gh-proxy.com/" + rawUrl,
		"https://ghfast.top/" + rawUrl,
		"https://ghproxy.net/" + rawUrl,
		"https://ghp.ci/" + rawUrl,
		rawUrl,
	}

	client := &http.Client{
		Timeout: 5 * time.Minute,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	var lastErr error
	for _, targetUrl := range mirrors {
		resp, err := client.Get(targetUrl)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			lastErr = fmt.Errorf("HTTP 状态码异常: %d (%s)", resp.StatusCode, targetUrl)
			continue
		}

		outFile, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			resp.Body.Close()
			return fmt.Errorf("创建本地临时安装包失败: %w", err)
		}

		_, err = io.Copy(outFile, resp.Body)
		outFile.Close()
		resp.Body.Close()

		if err == nil {
			// 下载成功
			return nil
		}
		lastErr = err
	}

	return fmt.Errorf("所有下载镜像源均失败: %w", lastErr)
}

// executeUpdate 执行更新全流程 (方案 B: 全量安装包静默更新)
func executeUpdate(downloadUrl, versionTag string) {
	if isDownloadingUpdate {
		return
	}
	isDownloadingUpdate = true
	defer func() {
		isDownloadingUpdate = false
	}()

	showBalloonNotification("正在下载更新", fmt.Sprintf("正在下载白虎面板新版本 %s 安装包，请稍候...", versionTag))

	tempDir := os.TempDir()
	installerPath := filepath.Join(tempDir, fmt.Sprintf("BaihuPanel-Setup-%s.exe", versionTag))

	err := downloadWithMirrors(downloadUrl, installerPath)
	if err != nil {
		showMessage("更新失败", fmt.Sprintf("下载新版本安装包失败：%v\n\n请检查网络连接后重试。", err), mbIconError)
		return
	}

	showBalloonNotification("下载完成", "新版本安装包已就绪，正在准备执行安装升级...")

	// 获取当前安装目录
	exePath, err := os.Executable()
	if err != nil {
		showMessage("更新失败", "无法获取当前程序安装路径", mbIconError)
		return
	}
	installDir := filepath.Dir(exePath)

	// 停止当前正在运行的白虎后台服务，释放文件锁
	stopPanelService()

	// 编写批处理启动器：静默安装并重新拉起托盘
	updaterBat := filepath.Join(tempDir, fmt.Sprintf("baihu_updater_%d.bat", time.Now().Unix()))
	batContent := fmt.Sprintf(`@echo off
chcp 65001 >nul
echo 正在安装白虎面板更新，请稍候...
timeout /t 1 /nobreak >nul
"%s" /SILENT /SUPPRESSMSGBOXES /NORESTART
timeout /t 1 /nobreak >nul
if exist "%s\baihu-tray.exe" (
    start "" "%s\baihu-tray.exe"
)
del "%s"
del "%%~f0"
`, installerPath, installDir, installDir, installerPath)

	if err := os.WriteFile(updaterBat, []byte(batContent), 0755); err != nil {
		showMessage("更新失败", fmt.Sprintf("生成更新引导脚本失败：%v", err), mbIconError)
		return
	}

	// 启动批处理脚本并退出托盘自身
	cmd := silentCmd("cmd.exe", "/c", updaterBat)
	if err := cmd.Start(); err != nil {
		showMessage("更新失败", fmt.Sprintf("启动更新程序失败：%v", err), mbIconError)
		return
	}

	// 退出托盘进程，让安装程序顺利覆盖
	os.Exit(0)
}

// checkAndTriggerUpdate 检查更新并提示/触发用户执行
func checkAndTriggerUpdate(manual bool) {
	if isDownloadingUpdate {
		if manual {
			showMessage("正在更新", "新版本正在后台下载中，请稍候...", mbIconInformation)
		}
		return
	}

	rel, asset, hasUpdate, err := checkLatestRelease()
	if err != nil {
		if manual {
			showMessage("检查更新失败", fmt.Sprintf("未能获取最新版本信息：%v\n请检查网络连接。", err), mbIconWarning)
		}
		return
	}

	latestReleaseInfo = rel
	latestAssetInfo = asset
	hasNewVersion = hasUpdate

	currVer := getCurrentVersion()

	if !hasUpdate {
		if manual {
			showMessage("已是最新版本", fmt.Sprintf("白虎面板当前已是最新版本 (%s)。", currVer), mbIconInformation)
		}
		return
	}

	// 发现新版本
	if manual {
		if showUpdateDialog(currVer, rel.TagName, rel.Body) {
			if asset != nil && asset.BrowserDownloadURL != "" {
				go executeUpdate(asset.BrowserDownloadURL, rel.TagName)
			}
		}
	} else {
		// 自动后台检查，通过托盘气球通知温和提示
		showBalloonNotification("发现新版本", fmt.Sprintf("白虎面板最新版本 %s 已发布，右键点击托盘即可快速升级。", rel.TagName))
	}
}

// startPeriodicUpdateCheck 启动后台定时检查更新 (启动后立即初检，后续每隔 2 小时检查一次)
func startPeriodicUpdateCheck() {
	go func() {
		// 启动后立即在后台异步初检，以便右键菜单快速显示更新状态
		checkAndTriggerUpdate(false)
		trimWorkingSet()

		ticker := time.NewTicker(2 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			checkAndTriggerUpdate(false)
			trimWorkingSet()
		}
	}()
}
