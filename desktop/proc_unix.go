//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func configureBackgroundCmd(cmd *exec.Cmd) {
	_ = cmd
}

func notifyStartupError(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
}
