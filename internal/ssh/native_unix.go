//go:build !windows

package ssh

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

func runNativeSSH(binary string, args []string) error {
	// Let the OS terminal and OpenSSH own all input/output. Catch terminal
	// hangup so the invocation's private agent/config are cleaned up.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGTERM)
	defer stop()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
