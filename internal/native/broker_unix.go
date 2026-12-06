//go:build !windows

package native

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Open creates a one-use, owner-only Unix socket. The terminal child receives
// only its pathname on argv; credentials travel in memory, never in argv,
// environment variables or a plaintext file.
func Open(request Request) (*Session, error) {
	if !Available() {
		return nil, ErrUnavailable
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return openWithLauncher(request, func(socket, alias string) error {
		spec, err := launchSpec(detectTerminal(), executable, socket, alias)
		if err != nil {
			return err
		}
		cmd := exec.Command(spec.Binary, spec.Args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		// The launching terminal may be an IPC client and exit immediately.
		// Do not tie SSH lifetime to the launcher PID.
		if err = cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }()
		return nil
	})
}

func openWithLauncher(request Request, launch func(socket, alias string) error) (*Session, error) {
	if request.Target == nil {
		return nil, fmt.Errorf("native session target is required")
	}
	dir, err := os.MkdirTemp("/tmp", "sk-native-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	if err = os.Chmod(socket, 0600); err != nil {
		return nil, err
	}
	if err = launch(socket, request.Target.Alias); err != nil {
		return nil, err
	}
	_ = listener.SetDeadline(time.Now().Add(launchTimeout))
	conn, err := listener.AcceptUnix()
	if err != nil {
		return nil, fmt.Errorf("terminal did not open a native SSH session: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(launchTimeout))
	if err = json.NewEncoder(conn).Encode(request); err != nil {
		conn.Close()
		return nil, err
	}
	// Acknowledge only after the child has decoded the handoff.
	var ready [1]byte
	if _, err = io.ReadFull(conn, ready[:]); err != nil || ready[0] != 1 {
		conn.Close()
		return nil, fmt.Errorf("native SSH handoff failed")
	}
	_ = conn.SetDeadline(time.Time{})
	done := make(chan struct{})
	go func() { defer close(done); defer conn.Close(); _, _ = io.Copy(io.Discard, conn) }()
	return &Session{ID: filepath.Base(dir), Alias: request.Target.Alias, Done: done}, nil
}

func Receive(socket string) (Request, io.Closer, error) {
	var request Request
	conn, err := net.DialTimeout("unix", socket, launchTimeout)
	if err != nil {
		return request, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(launchTimeout))
	if err = json.NewDecoder(io.LimitReader(conn, 4<<20)).Decode(&request); err != nil {
		conn.Close()
		return request, nil, err
	}
	if request.Target == nil {
		conn.Close()
		return request, nil, fmt.Errorf("missing native session target")
	}
	if _, err = conn.Write([]byte{1}); err != nil {
		conn.Close()
		return request, nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return request, conn, nil
}

// Handoff sends one scoped request to a child launched by the caller.
func Handoff(request Request, launch func(socket, alias string) error) (*Session, error) {
	return openWithLauncher(request, launch)
}
