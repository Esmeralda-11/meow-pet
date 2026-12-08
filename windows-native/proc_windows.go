//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

const createNoWindowFlag uint32 = 0x08000000

func configureBackgroundCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowFlag,
	}
}
