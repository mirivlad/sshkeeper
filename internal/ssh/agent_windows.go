//go:build windows

package ssh

import "fmt"

// Windows OpenSSH uses the system ssh-agent service rather than Unix sockets.
// Keep the secret-bearing background path disabled until it has a tested
// Windows-specific implementation; key/agent tunnels remain supported.
func SupportsPassphraseAgent() bool { return false }

func StartPassphraseAgent(identityFile, passphrase string) (*PassphraseAgent, error) {
	return nil, fmt.Errorf("managed passphrase agents are not supported on Windows; load the key into the Windows ssh-agent and use agent authentication")
}

func StopPassphraseAgent(pid int, dir string) {}

func (a *PassphraseAgent) Add(identityFile, passphrase string) error {
	return fmt.Errorf("managed passphrase agents are not supported on Windows")
}
