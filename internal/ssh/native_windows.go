//go:build windows

package ssh

import (
	"os"
	"os/exec"
)

func runNativeSSH(binary string, args []string) error {
	cmd := exec.Command(binary, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
