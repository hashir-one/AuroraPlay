//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmNull        = 0x0000
	wmCommand     = 0x0111
	wmApp         = 0x8000
	wmTrayIcon    = wmApp + 11
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	wmContextMenu = 0x007B

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010
	niifInfo   = 0x00000001

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001
	mfChecked   = 0x00000008
	tpmBottom   = 0x0020
	tpmRightBtn = 0x0002

	menuOpenApp    = 1001
	menuOpenDrive  = 1002
	menuDraftsInfo = 1003
	menuPauseSync  = 1004
	menuAutostart  = 1005
	menuQuitDaemon = 1006

	idiApplication = 32512
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW   = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW    = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW     = modUser32.NewProc("DefWindowProcW")
	procDestroyWindow      = modUser32.NewProc("DestroyWindow")
	procPostQuitMessage    = modUser32.NewProc("PostQuitMessage")
	procPostMessageW       = modUser32.NewProc("PostMessageW")
	procGetMessageW        = modUser32.NewProc("GetMessageW")
	procTranslateMessage   = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW   = modUser32.NewProc("DispatchMessageW")
	procLoadIconW          = modUser32.NewProc("LoadIconW")
	procCreatePopupMenu    = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW        = modUser32.NewProc("AppendMenuW")
	procDestroyMenu        = modUser32.NewProc("DestroyMenu")
	procGetCursorPos       = modUser32.NewProc("GetCursorPos")
	procSetForegroundWin   = modUser32.NewProc("SetForegroundWindow")
	procTrackPopupMenu     = modUser32.NewProc("TrackPopupMenu")
	procShellNotifyIconW   = modShell32.NewProc("Shell_NotifyIconW")
	procExtractIconExW     = modShell32.NewProc("ExtractIconExW")
	procDestroyIcon        = modUser32.NewProc("DestroyIcon")
	procGetModuleHandleW   = modKernel32.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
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

type winPoint struct {
	x int32
	y int32
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type notifyIconDataW struct {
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

type trayCallbacks struct {
	DriveLetter      func() string
	PendingDrafts    func() int
	IsSyncPaused     func() bool
	ToggleSyncPaused func()
	IsAutostart      func() bool
	ToggleAutostart  func()
	Quit             func()
}

type trayController struct {
	cb trayCallbacks

	mu      sync.Mutex
	hwnd    uintptr
	hIcon   uintptr
	ownIcon bool
	started bool
	doneCh  chan struct{}
}

var (
	activeTrayMu sync.Mutex
	activeTray   *trayController
)

func copyUTF16Fixed(dst []uint16, s string) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	if len(u) > len(dst) {
		u = u[:len(dst)-1]
		u = append(u, 0)
	}
	copy(dst, u)
}

func startTrayController(cb trayCallbacks) *trayController {
	tc := &trayController{
		cb:     cb,
		doneCh: make(chan struct{}),
	}
	activeTrayMu.Lock()
	activeTray = tc
	activeTrayMu.Unlock()

	go tc.run()
	return tc
}

func (tc *trayController) Stop() {
	tc.mu.Lock()
	hwnd := tc.hwnd
	started := tc.started
	tc.mu.Unlock()
	if !started {
		return
	}
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	<-tc.doneCh
}

func (tc *trayController) Notify(title, body string) {
	tc.mu.Lock()
	hwnd := tc.hwnd
	hIcon := tc.hIcon
	tc.mu.Unlock()
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifInfo
	nid.hIcon = hIcon
	nid.dwInfoFlags = niifInfo
	copyUTF16Fixed(nid.szInfoTitle[:], title)
	copyUTF16Fixed(nid.szInfo[:], body)
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func loadTrayIcon() (uintptr, bool) {
	if exe, err := os.Executable(); err == nil {
		appExe := filepath.Join(filepath.Dir(exe), "AuroraPlay.exe")
		if _, sErr := os.Stat(appExe); sErr == nil {
			pPtr, _ := windows.UTF16PtrFromString(appExe)
			var smallIcon uintptr
			n, _, _ := procExtractIconExW.Call(
				uintptr(unsafe.Pointer(pPtr)),
				0,
				0,
				uintptr(unsafe.Pointer(&smallIcon)),
				1,
			)
			if n > 0 && smallIcon != 0 {
				return smallIcon, true
			}
		}
	}
	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
	return hIcon, false
}

func launchAuroraPlayBesideDaemon() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	appExe := filepath.Join(filepath.Dir(exe), "AuroraPlay.exe")
	if _, err := os.Stat(appExe); err == nil {
		cmd := exec.Command(appExe)
		_ = cmd.Start()
	}
}

func openDriveInExplorer(letter string) {
	target := fmt.Sprintf("%s:\\", normalizeDriveLetter(letter))
	_ = exec.Command("explorer.exe", target).Start()
}

func trayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeTrayMu.Lock()
	tc := activeTray
	activeTrayMu.Unlock()

	switch uint32(msg) {
	case wmTrayIcon:
		if tc == nil {
			return 0
		}
		ev := uint32(lParam & 0xFFFF)
		if ev == wmLButtonDbl {
			launchAuroraPlayBesideDaemon()
			return 0
		}
		if ev == wmRButtonUp || ev == wmContextMenu {
			tc.showMenu(hwnd)
			return 0
		}
	case wmCommand:
		if tc == nil {
			return 0
		}
		switch int(wParam & 0xFFFF) {
		case menuOpenApp, menuDraftsInfo:
			launchAuroraPlayBesideDaemon()
		case menuOpenDrive:
			letter := "Z"
			if tc.cb.DriveLetter != nil {
				letter = tc.cb.DriveLetter()
			}
			openDriveInExplorer(letter)
		case menuPauseSync:
			if tc.cb.ToggleSyncPaused != nil {
				tc.cb.ToggleSyncPaused()
			}
		case menuAutostart:
			if tc.cb.ToggleAutostart != nil {
				tc.cb.ToggleAutostart()
			}
		case menuQuitDaemon:
			if tc.cb.Quit != nil {
				go tc.cb.Quit()
			}
		}
		return 0
	case wmClose:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (tc *trayController) showMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	letter := "Z"
	if tc.cb.DriveLetter != nil {
		letter = normalizeDriveLetter(tc.cb.DriveLetter())
	}
	drafts := 0
	if tc.cb.PendingDrafts != nil {
		drafts = tc.cb.PendingDrafts()
	}
	paused := false
	if tc.cb.IsSyncPaused != nil {
		paused = tc.cb.IsSyncPaused()
	}
	auto := false
	if tc.cb.IsAutostart != nil {
		auto = tc.cb.IsAutostart()
	}

	addItem := func(flags uint32, id uintptr, label string) {
		var lp uintptr
		if label != "" {
			p, _ := windows.UTF16PtrFromString(label)
			lp = uintptr(unsafe.Pointer(p))
		}
		_, _, _ = procAppendMenuW.Call(hMenu, uintptr(flags), id, lp)
	}

	addItem(mfString, menuOpenApp, "Open AuroraPlay")
	addItem(mfString, menuOpenDrive, fmt.Sprintf("Open %s:\\ in Explorer", letter))
	if drafts > 0 {
		addItem(mfString, menuDraftsInfo, fmt.Sprintf("Pending Drafts (%d) — Review", drafts))
	} else {
		addItem(mfString|mfGrayed, menuDraftsInfo, "No Pending Drafts")
	}
	addItem(mfSeparator, 0, "")
	pauseFlags := uint32(mfString)
	pauseLabel := "Pause Sync"
	if paused {
		pauseFlags |= mfChecked
		pauseLabel = "Resume Sync (Paused)"
	}
	addItem(pauseFlags, menuPauseSync, pauseLabel)
	autoFlags := uint32(mfString)
	if auto {
		autoFlags |= mfChecked
	}
	addItem(autoFlags, menuAutostart, "Start on Windows Login")
	addItem(mfSeparator, 0, "")
	addItem(mfString, menuQuitDaemon, "Quit Drive Daemon")

	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWin.Call(hwnd)
	_, _, _ = procTrackPopupMenu.Call(hMenu, tpmBottom|tpmRightBtn, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

func (tc *trayController) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(tc.doneCh)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsName, _ := windows.UTF16PtrFromString("AuroraDriveTrayClass")
	hIcon, ownIcon := loadTrayIcon()

	var wc wndClassExW
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	wc.lpfnWndProc = syscall.NewCallback(trayWndProc)
	wc.hInstance = hInst
	wc.hIcon = hIcon
	wc.lpszClassName = clsName
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	title, _ := windows.UTF16PtrFromString("AuroraDrive Daemon")
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(title)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		if ownIcon && hIcon != 0 {
			_, _, _ = procDestroyIcon.Call(hIcon)
		}
		return
	}

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayIcon
	nid.hIcon = hIcon
	copyUTF16Fixed(nid.szTip[:], "AuroraDrive — Background Storage Daemon")
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

	tc.mu.Lock()
	tc.hwnd = hwnd
	tc.hIcon = hIcon
	tc.ownIcon = ownIcon
	tc.started = true
	tc.mu.Unlock()

	var msg winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	var del notifyIconDataW
	del.cbSize = uint32(unsafe.Sizeof(del))
	del.hWnd = hwnd
	del.uID = 1
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&del)))

	if ownIcon && hIcon != 0 {
		_, _, _ = procDestroyIcon.Call(hIcon)
	}
	tc.mu.Lock()
	tc.hwnd = 0
	tc.mu.Unlock()
	activeTrayMu.Lock()
	if activeTray == tc {
		activeTray = nil
	}
	activeTrayMu.Unlock()
}
