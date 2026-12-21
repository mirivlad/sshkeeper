//go:build !windows

package ssh

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/mirivlad/sshkeeper/internal/config"
	"github.com/mirivlad/sshkeeper/internal/model"
)

func TestNativeSSHHelper(t *testing.T) {
	if os.Getenv("SK_NATIVE_PTY_HELPER") != "1" {
		return
	}
	profile := &model.Server{Alias: "fixture", Host: "localhost", Port: 22, User: "test", AuthMethod: model.AuthAgent}
	if err := ConnectNativeResolved(&config.Config{SSH: config.SSHConfig{Binary: os.Getenv("SK_NATIVE_PTY_BINARY")}}, profile, nil, nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestNativeSSHPreservesTTYSizeTermAndInput(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-ssh")
	body := "#!/bin/sh\n[ -t 0 ] && [ -t 1 ] || exit 3\nprintf 'TERM=%s\\n' \"$TERM\"\nstty size\nstty raw -echo\nprintf 'READY\\n'\ndd bs=1 count=5 2>/dev/null | od -An -tx1\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestNativeSSHHelper$")
	cmd.Env = append(os.Environ(), "SK_NATIVE_PTY_HELPER=1", "SK_NATIVE_PTY_BINARY="+script, "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 31, Cols: 103})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	defer cmd.Process.Kill()
	chunks := make(chan string, 32)
	go func() {
		defer close(chunks)
		buf := make([]byte, 4096)
		for {
			n, err := tty.Read(buf)
			if n > 0 {
				chunks <- string(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	var output strings.Builder
	deadline := time.After(5 * time.Second)
	for !strings.Contains(output.String(), "READY") {
		select {
		case chunk, ok := <-chunks:
			if !ok {
				t.Fatalf("early exit: %q", output.String())
			}
			output.WriteString(chunk)
		case <-deadline:
			t.Fatal("native child did not reach raw input")
		}
	}
	if !strings.Contains(output.String(), "TERM=xterm-256color") || !strings.Contains(output.String(), "31 103") {
		t.Fatalf("terminal changed: %q", output.String())
	}
	if _, err = tty.Write([]byte("\x1b[21~")); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case chunk, ok := <-chunks:
			if !ok {
				if err = cmd.Wait(); err != nil {
					t.Fatal(err)
				}
				// BSD od pads each byte with extra spaces.
				if !strings.Contains(strings.Join(strings.Fields(output.String()), " "), "1b 5b 32 31 7e") {
					t.Fatalf("F10 bytes changed: %q", output.String())
				}
				return
			}
			output.WriteString(chunk)
		case <-deadline:
			t.Fatal("native child did not exit")
		}
	}
}
