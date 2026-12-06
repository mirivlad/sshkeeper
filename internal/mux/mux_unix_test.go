//go:build !windows

package mux

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/mirivlad/sshkeeper/internal/model"
	"github.com/mirivlad/sshkeeper/internal/native"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "__mux-detach" {
		(&Manager{Socket: os.Args[2]}).DetachFailed(os.Args[3])
		os.Exit(0)
	}
	if len(os.Args) == 6 && os.Args[1] == "__mux-nav" {
		manager := &Manager{Socket: os.Args[2]}
		if err := manager.Navigate(os.Args[3], os.Args[4], os.Args[5]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	if len(os.Args) == 3 && os.Args[1] == "__mux-session" {
		req, conn, err := native.Receive(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		defer conn.Close()
		switch req.Target.StartupCommand {
		case "fail":
			fmt.Println("FIXTURE_ERROR")
			if err := RecordExit(23); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(24)
			}
			os.Exit(23)
		case "exit":
			_ = RecordExit(0)
			os.Exit(0)
		case "mc":
			cmd := exec.Command("mc", "-x", "-u")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				os.Exit(1)
			}
			_ = RecordExit(0)
			os.Exit(0)

		default:
			cmd := exec.Command("sh", "-c", "stty size; printf 'FIXTURE_READY\\n'; read line; printf 'RECEIVED:%s\\n' \"$line\"")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				os.Exit(1)
			}
			_ = RecordExit(0)
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}
func newTestManager(t *testing.T) *Manager {
	t.Helper()
	if !Available() {
		t.Skip("tmux is not installed")
	}
	manager := New(t.TempDir())
	t.Cleanup(func() { _, _ = manager.run("kill-server") })
	return manager
}
func launchFixture(t *testing.T, m *Manager, alias, command string) string {
	t.Helper()
	id, err := m.NewID()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	req := native.Request{Target: &model.Server{ID: 5, Alias: alias, StartupCommand: command}}
	_, err = native.Handoff(req, func(socket, _ string) error { return m.Launch(id, alias, 5, exe, socket) })
	if err != nil {
		t.Fatal(err)
	}
	return id
}
func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(25 * time.Millisecond)
	}
}
func TestManagedSessionsLifecycle(t *testing.T) {
	m := newTestManager(t)
	a := launchFixture(t, m, "same server", "")
	b := launchFixture(t, m, "same server", "")
	sessions, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0].Keep || sessions[1].Keep {
		t.Fatalf("new sessions: %+v", sessions)
	}
	if err = m.SetKeep(a, true); err != nil {
		t.Fatal(err)
	}
	// Recreate manager to model an ordinary dashboard restart.
	restored := &Manager{Socket: m.Socket, Prefix: m.Prefix}
	if err = restored.CloseTransient(); err != nil {
		t.Fatal(err)
	}
	sessions, err = restored.List()
	if err != nil || len(sessions) != 1 || sessions[0].ID != a || !sessions[0].Keep {
		t.Fatalf("retention: %+v %v", sessions, err)
	}
	if a == b {
		t.Fatal("duplicate id")
	}
	failed := launchFixture(t, m, "failed", "fail")
	deadline := time.Now().Add(2 * time.Second)
	for {
		items, err := m.List()
		found := false
		for _, s := range items {
			if s.ID == failed && s.Dead && s.ExitStatus == "23" {
				found = true
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			out, _ := m.run("list-panes", "-a", "-F", "#{session_name} #{pane_dead} #{pane_dead_status} #{pane_start_command}")
			t.Fatalf("failure status missing: %+v %v; panes: %s", items, err, out)
		}
		time.Sleep(25 * time.Millisecond)
	}
	out, err := m.run("capture-pane", "-p", "-S", "-", "-t", target(failed)+":0")
	if err != nil || !strings.Contains(out, "FIXTURE_ERROR") {
		t.Fatalf("error output lost: %q %v", out, err)
	}
	if err = m.Close(failed); err != nil {
		t.Fatal(err)
	}
	clean := launchFixture(t, m, "clean", "exit")
	waitFor(t, func() bool {
		items, _ := m.List()
		for _, s := range items {
			if s.ID == clean {
				return false
			}
		}
		return true
	})
	if err = m.SetKeep(a, false); err != nil {
		t.Fatal(err)
	}
	if err = m.CloseTransient(); err != nil {
		t.Fatal(err)
	}
	if items, err := m.List(); err != nil || len(items) != 0 {
		t.Fatalf("cleanup: %+v %v", items, err)
	}
}
func TestManagedAttachDetach(t *testing.T) {
	t.Setenv("LANG", "C")
	t.Setenv("LC_ALL", "C")
	m := newTestManager(t)
	id := launchFixture(t, m, "attach", "")
	waitFor(t, func() bool {
		out, _ := m.run("capture-pane", "-p", "-t", target(id)+":0")
		return strings.Contains(out, "FIXTURE_READY")
	})
	cmd := m.command("attach-session", "-t", target(id))
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 28, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	defer cmd.Process.Kill()
	ready := make(chan struct{})
	go func() {
		defer close(ready)
		b := make([]byte, 8192)
		for {
			if _, err := tty.Read(b); err != nil {
				return
			}
		}
	}()
	waitFor(t, func() bool {
		out, _ := m.run("list-clients", "-F", "#{session_name}")
		return strings.Contains(out, id)
	})
	if _, err = tty.Write([]byte{0x02, '0'}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("prefix did not detach")
	}
	if items, err := m.List(); err != nil || len(items) != 1 || items[0].Dead {
		t.Fatalf("detach terminated session: %+v %v", items, err)
	}
	out, err := m.run("list-keys", "-T", "root")
	if err != nil || out != "" {
		t.Fatalf("unexpected global bindings: %s %v", out, err)
	}
	// User's default tmux socket is never used. Our manager's socket is specific to its data dir.
	if New(filepath.Join(t.TempDir(), "other")).Socket == m.Socket {
		t.Fatal("socket collision")
	}
}

func TestManagedMidnightCommanderF10(t *testing.T) {
	if _, err := exec.LookPath("mc"); err != nil {
		t.Skip("mc unavailable")
	}
	m := newTestManager(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("LANG", "C")
	t.Setenv("LC_ALL", "C")
	config := filepath.Join(home, ".config", "mc")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "ini"), []byte("[Midnight-Commander]\nconfirm_exit=false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	id := launchFixture(t, m, "mc", "mc")
	cmd := m.command("attach-session", "-t", target(id))
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 28, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	defer cmd.Process.Kill()
	go func() {
		b := make([]byte, 8192)
		for {
			if _, err := tty.Read(b); err != nil {
				return
			}
		}
	}()
	waitFor(t, func() bool {
		out, _ := m.run("capture-pane", "-p", "-t", id+":0")
		return strings.Contains(out, "Quit")
	})
	if _, err := tty.Write([]byte("\x1b[21~")); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("F10 did not exit MC")
	}
	waitFor(t, func() bool { items, err := m.List(); return err == nil && len(items) == 0 })
}

func TestManagedTabNavigation(t *testing.T) {
	t.Setenv("SSHKEEPER_PREFIX", "C-b")
	m := newTestManager(t)
	a := launchFixture(t, m, "first-server", "")
	b := launchFixture(t, m, "second-server", "")
	failed := launchFixture(t, m, "failed-server", "fail")
	waitFor(t, func() bool { s, err := m.Find(failed); return err == nil && s.Dead })
	if err := m.EnsureTabs(); err != nil {
		t.Fatal(err)
	}
	sa, err := m.Find(a)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := m.Find(b)
	if err != nil {
		t.Fatal(err)
	}
	if sa.Tab != 1 || sb.Tab != 2 {
		t.Fatalf("bad tab numbering: %d %d", sa.Tab, sb.Tab)
	}
	format, err := m.run("show-option", "-v", "-t", a, "status-format[0]")
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := m.run("display-message", "-p", "-t", a+":0", format)
	t.Logf("status: %q", rendered)
	if err != nil || !strings.Contains(rendered, "1 first-server") || !strings.Contains(rendered, "2 second-server") || strings.Contains(rendered, "failed-server") || strings.Index(rendered, "1 first-server") > strings.Index(rendered, "2 second-server") || !strings.Contains(rendered, "colour114") {
		t.Fatalf("bad tab bar: %q %v", rendered, err)
	}
	cmd := m.command("attach-session", "-t", a)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 28, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	defer cmd.Process.Kill()
	go func() {
		buf := make([]byte, 8192)
		for {
			if _, err := tty.Read(buf); err != nil {
				return
			}
		}
	}()
	attached := func(id string) bool { out, _ := m.run("list-clients", "-F", "#{session_name}"); return out == id }
	waitFor(t, func() bool { return attached(a) })
	if _, err = tty.Write([]byte{2, '2'}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return attached(b) })
	if _, err = tty.Write([]byte("\x02\x1b[D")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return attached(a) })
	if _, err = tty.Write([]byte("\x02\x1b[C")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return attached(b) })
	// Dead slot is skipped and retains its separate diagnostic output.
	if _, err = tty.Write([]byte{2, '3'}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if !attached(b) {
		t.Fatal("dead pane was selected")
	}
	if _, err = tty.Write([]byte{2, '0'}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("detach failed")
	}
	for _, id := range []string{a, b} {
		out, err := m.run("capture-pane", "-p", "-t", id+":0")
		if err != nil || !strings.Contains(out, "FIXTURE_READY") {
			t.Fatalf("session lost: %s %v", out, err)
		}
	}
	log, err := m.FailureLog(failed)
	if err != nil || !strings.Contains(log, "FIXTURE_ERROR") {
		t.Fatalf("diagnostic missing: %q %v", log, err)
	}
}

func TestManagedFailureReturnsToManager(t *testing.T) {
	m := newTestManager(t)
	id := launchFixture(t, m, "unexpected", "")
	cmd := m.command("attach-session", "-t", id)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 28, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	defer cmd.Process.Kill()
	go func() {
		buf := make([]byte, 8192)
		for {
			if _, err := tty.Read(buf); err != nil {
				return
			}
		}
	}()
	waitFor(t, func() bool { out, _ := m.run("list-clients", "-F", "#{session_name}"); return out == id })
	// Kill only our isolated fixture child to exercise unexpected termination,
	// where the normal RecordExit path cannot run.
	pid, err := m.run("display-message", "-p", "-t", id+":0", "#{pane_pid}")
	if err != nil {
		t.Fatal(err)
	}
	if err = exec.Command("kill", "-KILL", pid).Run(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("failed session trapped the client")
	}
	waitFor(t, func() bool { s, err := m.Find(id); return err == nil && s.Dead })
	if _, err = m.FailureLog(id); err != nil {
		t.Fatal(err)
	}
}
