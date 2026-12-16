//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	createNoWindowFlag uint32  = 0x08000000
	mbIconErrorTopmost uintptr = 0x00000010 | 0x00040000
)

var procStartupMessageBoxW = user32.NewProc("MessageBoxW")

func configureBackgroundCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowFlag,
	}
}

func notifyStartupError(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
	if strings.TrimSpace(os.Getenv("MEOW_HEADLESS")) == "1" {
		return
	}
	tPtr, err1 := syscall.UTF16PtrFromString(title)
	mPtr, err2 := syscall.UTF16PtrFromString(msg)
	if err1 != nil || err2 != nil {
		return
	}
	if procStartupMessageBoxW.Find() == nil {
		procStartupMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), mbIconErrorTopmost)
		runtime.KeepAlive(mPtr)
		runtime.KeepAlive(tPtr)
	}
}
