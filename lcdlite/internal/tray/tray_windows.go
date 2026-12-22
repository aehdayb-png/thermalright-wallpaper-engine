//go:build windows

// Package tray provides a minimal notification-area icon with a right-click menu.
package tray

import (
	"encoding/binary"
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassEx   = user32.NewProc("RegisterClassExW")
	pCreateWindowEx    = user32.NewProc("CreateWindowExW")
	pDefWindowProc     = user32.NewProc("DefWindowProcW")
	pGetMessage        = user32.NewProc("GetMessageW")
	pTranslateMessage  = user32.NewProc("TranslateMessage")
	pDispatchMessage   = user32.NewProc("DispatchMessageW")
	pPostMessage       = user32.NewProc("PostMessageW")
	pPostQuitMessage   = user32.NewProc("PostQuitMessage")
	pDestroyWindow     = user32.NewProc("DestroyWindow")
	pCreatePopupMenu   = user32.NewProc("CreatePopupMenu")
	pAppendMenu        = user32.NewProc("AppendMenuW")
	pTrackPopupMenu    = user32.NewProc("TrackPopupMenu")
	pDestroyMenu       = user32.NewProc("DestroyMenu")
	pSetForegroundWin  = user32.NewProc("SetForegroundWindow")
	pGetCursorPos      = user32.NewProc("GetCursorPos")
	pLoadIcon          = user32.NewProc("LoadIconW")
	pCreateIconFromRes = user32.NewProc("CreateIconFromResourceEx")
	pRegisterWindowMsg = user32.NewProc("RegisterWindowMessageW")
	pShellNotifyIcon   = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandle   = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmDestroy   = 0x0002
	wmClose     = 0x0010
	wmApp       = 0x8000
	wmTray      = wmApp + 1
	wmLButtonUp = 0x0202
	wmLDblClk   = 0x0203
	wmRButtonUp = 0x0205
	nimAdd      = 0
	nimDelete   = 2
	nifMessage  = 1
	nifIcon     = 2
	nifTip      = 4
	mfString    = 0
	tpmReturn   = 0x100
	tpmRight    = 0x2
	idOpen      = 1
	idQuit      = 3
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct{ X, Y int32 }

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	priv    uint32
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

var (
	mu             sync.Mutex
	hwndMain       uintptr
	nid            notifyIconData
	onOpen         func()
	onQuit         func()
	taskbarCreated uint32
)

// makeIcon builds a 32x32 icon (rounded blue tile with a bright "screen") as an RT_ICON image.
func makeIcon() uintptr {
	const n = 32
	hdr := make([]byte, 40)
	binary.LittleEndian.PutUint32(hdr[0:], 40)
	binary.LittleEndian.PutUint32(hdr[4:], n)
	binary.LittleEndian.PutUint32(hdr[8:], n*2) // XOR + AND masks
	binary.LittleEndian.PutUint16(hdr[12:], 1)
	binary.LittleEndian.PutUint16(hdr[14:], 32)
	pix := make([]byte, n*n*4)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			o := ((n-1-y)*n + x) * 4 // bottom-up
			// rounded tile
			dx, dy := float64(x)-15.5, float64(y)-15.5
			if dx*dx*dx*dx+dy*dy*dy*dy > 15.2*15.2*15.2*15.2 {
				continue // transparent corner
			}
			b, g, r := byte(0xE0), byte(0x7A), byte(0x2F) // BGR of #2F7AE0
			if x >= 6 && x <= 25 && y >= 9 && y <= 22 { // screen
				b, g, r = 0xFF, 0xF4, 0xE8
				if x >= 8 && x <= 23 && y >= 11 && y <= 20 {
					b, g, r = 0x60, 0x2A, 0x14
					if y >= 14 && y <= 17 && x >= 10 && x <= 21 {
						b, g, r = 0xFF, 0xC8, 0x60
					}
				}
			}
			pix[o], pix[o+1], pix[o+2], pix[o+3] = b, g, r, 0xFF
		}
	}
	mask := make([]byte, 4*n) // all zero = opaque; alpha channel does the shaping
	data := append(append(hdr, pix...), mask...)
	h, _, _ := pCreateIconFromRes.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 1, 0x00030000, n, n, 0)
	if h == 0 {
		h, _, _ = pLoadIcon.Call(0, 32512) // IDI_APPLICATION
	}
	return h
}

func addIcon() {
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwndMain
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTray
	if nid.hIcon == 0 {
		nid.hIcon = makeIcon()
	}
	tip, _ := syscall.UTF16FromString("LCD Lite")
	copy(nid.szTip[:], tip)
	pShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func wndProc(hwnd, m, wp, lp uintptr) uintptr {
	switch uint32(m) {
	case wmTray:
		switch uint32(lp) & 0xFFFF {
		case wmLButtonUp, wmLDblClk:
			if onOpen != nil {
				go onOpen()
			}
		case wmRButtonUp:
			showMenu(hwnd)
		}
		return 0
	case wmClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		pPostQuitMessage.Call(0)
		return 0
	}
	if taskbarCreated != 0 && uint32(m) == taskbarCreated { // explorer restarted
		addIcon()
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, m, wp, lp)
	return r
}

func showMenu(hwnd uintptr) {
	h, _, _ := pCreatePopupMenu.Call()
	if h == 0 {
		return
	}
	defer pDestroyMenu.Call(h)
	add := func(id uintptr, text string) {
		p, _ := syscall.UTF16PtrFromString(text)
		pAppendMenu.Call(h, mfString, id, uintptr(unsafe.Pointer(p)))
	}
	add(idOpen, "Open LCD Lite")
	add(idQuit, "Quit")
	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWin.Call(hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(h, tpmReturn|tpmRight, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	switch cmd {
	case idOpen:
		if onOpen != nil {
			go onOpen()
		}
	case idQuit:
		if onQuit != nil {
			go onQuit()
		}
	}
}

// Run shows the icon and pumps messages until Stop is called or the window is destroyed.
// It must be called on its own goroutine.
func Run(open, quit func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("tray crashed")
		}
	}()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	onOpen, onQuit = open, quit
	hInst, _, _ := pGetModuleHandle.Call(0)
	name, _ := syscall.UTF16PtrFromString("LCDLiteTrayWnd")
	cls := wndClassEx{lpfnWndProc: syscall.NewCallback(wndProc), hInstance: hInst, lpszClassName: name}
	cls.cbSize = uint32(unsafe.Sizeof(cls))
	if a, _, e := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&cls))); a == 0 {
		return e
	}
	tb, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := pRegisterWindowMsg.Call(uintptr(unsafe.Pointer(tb)))
	taskbarCreated = uint32(r)
	const hwndMessage = ^uintptr(2) // HWND_MESSAGE (-3)
	h, _, e := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, hwndMessage, 0, hInst, 0)
	if h == 0 {
		return e
	}
	mu.Lock()
	hwndMain = h
	mu.Unlock()
	addIcon()
	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return nil
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// Stop removes the icon and ends Run.
func Stop() {
	mu.Lock()
	h := hwndMain
	mu.Unlock()
	if h != 0 {
		pPostMessage.Call(h, wmClose, 0, 0)
	}
}
