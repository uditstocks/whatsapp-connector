//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// keepAwake stops Windows from going to sleep while kuku runs, so messages keep
// arriving and ChatGPT can reach it. The screen can still turn off.
func keepAwake() {
	const esContinuous, esSystemRequired = 0x80000000, 0x00000001
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	if proc.Find() != nil {
		return
	}
	go func() {
		// The setting belongs to one OS thread, so pin this goroutine to it forever.
		runtime.LockOSThread()
		proc.Call(uintptr(esContinuous | esSystemRequired))
		select {}
	}()
}

func startupFile() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup`, "kuku.cmd")
}

func setAutostart(on bool) (string, error) {
	path := startupFile()
	if !on {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			err = nil
		}
		return path, err
	}
	exe, err := os.Executable()
	if err != nil {
		return path, err
	}
	script := "@echo off\r\nstart \"kuku\" /min \"" + exe + "\"\r\n"
	return path, os.WriteFile(path, []byte(script), 0o644)
}
