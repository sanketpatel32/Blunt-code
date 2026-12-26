package main

import (
	"errors"
	"path/filepath"
	"runtime"
	"unsafe"

	"bluntcode/internal/config"
	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

const desktopSupported = true

var user32 = windows.NewLazySystemDLL("user32.dll")
var windowProperty = windows.StringToUTF16Ptr("BluntCode.ServerPort")

// Windows 11 24H2+ honors the detached manifest policy. On older systems
// release a launch-only console immediately. Never detach a caller's shell.
func prepareDesktop() bool {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	var ids [2]uint32
	n, _, _ := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	if n == 1 {
		ok, _, _ := kernel.NewProc("FreeConsole").Call()
		return ok != 0
	}
	return n == 0
}

func desktopError(err error) {
	msg, _ := windows.UTF16PtrFromString(err.Error())
	_, _ = windows.MessageBox(0, msg, windows.StringToUTF16Ptr("Blunt Code"), windows.MB_ICONERROR)
}

// A server-only instance has no marked window. In that case the caller
// opens the first view against the already authenticated server.
func focusDesktop(port int) bool {
	var found bool
	get := user32.NewProc("GetPropW")
	_ = windows.EnumWindows(windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		value, _, _ := get.Call(uintptr(hwnd), uintptr(unsafe.Pointer(windowProperty)))
		if value != uintptr(port) {
			return 1
		}
		if minimized, _, _ := user32.NewProc("IsIconic").Call(uintptr(hwnd)); minimized != 0 {
			user32.NewProc("ShowWindowAsync").Call(uintptr(hwnd), windows.SW_RESTORE)
		}
		user32.NewProc("SetForegroundWindow").Call(uintptr(hwnd))
		found = true
		return 0
	}), nil)
	return found
}

// WebView2 initializes COM on the main thread. Keep its message loop there.
func runDesktop(url string, port int, served <-chan struct{}) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir, err := config.DefaultDataDir()
	if err != nil {
		return err
	}
	if version, err := webviewloader.GetInstalledVersion(); err != nil || version == "" {
		return errors.New("install Microsoft Edge WebView2 Runtime or start with --no-browser")
	}
	view := webview.NewWithOptions(webview.WebViewOptions{
		DataPath:      filepath.Join(dir, "WebView2"),
		AutoFocus:     true,
		WindowOptions: webview.WindowOptions{Title: "Blunt Code", Width: 1120, Height: 760, Center: true},
	})
	if view == nil {
		return errors.New("could not start Blunt Code desktop. Try --no-browser")
	}
	// Associate the window with this loopback instance for repeat launches.
	hwnd := uintptr(view.Window())
	// The installer and updater can launch with SW_HIDE. Show the app itself.
	user32.NewProc("ShowWindow").Call(hwnd, windows.SW_SHOW)
	user32.NewProc("SetPropW").Call(hwnd, uintptr(unsafe.Pointer(windowProperty)), uintptr(port))
	closed := make(chan struct{})
	defer close(closed)
	go func() {
		select {
		case <-served:
			view.Dispatch(view.Destroy)
		case <-closed:
		}
	}()
	view.Navigate(url)
	view.Run()
	return nil
}
