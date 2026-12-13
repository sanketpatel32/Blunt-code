package main

import (
	"errors"
	"path/filepath"
	"unsafe"

	"bluntcode/internal/config"
	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

const desktopSupported = true

// WebView2 initializes COM on the main thread. Keep its message loop there.
func runDesktop(url string, served <-chan struct{}) error {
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
	// Hide only a console created for this launch, never the caller's terminal.
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	var ids [2]uint32
	if n, _, _ := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), 2); n == 1 {
		hwnd, _, _ := kernel.NewProc("GetConsoleWindow").Call()
		windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow").Call(hwnd, 0)
	}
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
