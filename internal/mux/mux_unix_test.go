//go:build !windows

package mux

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		case "history":
			for i := 1; i <= 5000; i++ {
				fmt.Printf("line-%04d\n", i)
			}
			var line string
			fmt.Scanln(&line)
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
	t.Setenv("SSHKEEPER_PREFIX", "")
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
	var output strings.Builder
	go func() {
		defer close(ready)
		_, _ = io.Copy(&output, tty)
	}()
	waitFor(t, func() bool {
		out, _ := m.run("list-clients", "-F", "#{session_name}")
		return strings.Contains(out, id)
	})
	for _, step := range []struct{ key, prefix string }{{"\x07", "1"}, {"\x1b", "0"}} {
		if _, err := io.WriteString(tty, step.key); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool {
			out, _ := m.run("list-clients", "-F", "#{client_prefix}")
			return strings.TrimSpace(out) == step.prefix
		})
	}
	if _, err = tty.Write([]byte{0x07, '0'}); err != nil {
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
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("tty still open after detach")
	}
	frame := output.String()
	if !strings.Contains(frame, "Ctrl+G") || !strings.Contains(frame, "CONTROL") || !strings.Contains(frame, "Space menu") {
		t.Fatalf("missing footer: %q", frame)
	}
	if strings.Contains(frame, "\x1b[?1049") || strings.Contains(frame, "\x1b[2J") {
		t.Fatal("tmux reset the shared screen on attach or detach")
	}
	if items, err := m.List(); err != nil || len(items) != 1 || items[0].Dead {
		t.Fatalf("detach terminated session: %+v %v", items, err)
	}
	out, err := m.run("list-keys", "-T", "root")
	if err != nil || !strings.Contains(out, "WheelUpPane") {
		t.Fatalf("wheel binding missing: %s %v", out, err)
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			t.Fatalf("invalid binding: %s", line)
		}
		switch fields[3] {
		case "MouseDown1StatusLeft", "MouseUp1StatusRight", "MouseDown1Status",
			"WheelUpPane", "MouseDrag1Pane", "DoubleClick1Pane", "TripleClick1Pane", "MouseDown2Pane",
			"M-v", "S-IC":
		default:
			t.Fatalf("unexpected global binding: %s", line)
		}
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
	if err != nil || !strings.Contains(rendered, "1 first-server") || !strings.Contains(rendered, "2 second-server") || strings.Contains(rendered, "failed-server") || strings.Index(rendered, "1 first-server") > strings.Index(rendered, "2 second-server") || !strings.Contains(rendered, "[list=focus]") || !strings.Contains(rendered, "[0 Servers]") || !strings.Contains(rendered, "[Session]") {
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
	// tmux 3.4 added user-defined mouse ranges. Exercise both click
	// switching and the existing numbered keyboard shortcut.
	if strings.Contains(rendered, "range=user|2") {
		if _, err = tty.Write([]byte("\x1b[<0;35;1M\x1b[<0;35;1m")); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return attached(b) })
		if _, err = tty.Write([]byte{2, '1'}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return attached(a) })
	}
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

func TestManagedMouseHistoryAndExplicitCopy(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("SSH_CONNECTION", "fixture")
	t.Setenv("SSHKEEPER_PREFIX", "")
	m := newTestManager(t)
	id := launchFixture(t, m, "scroll", "history")
	other := launchFixture(t, m, "other", "")
	cmd := m.command("attach-session", "-t", id)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 28, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	go io.Copy(io.Discard, tty)
	write := func(keys string) {
		t.Helper()
		if _, err := io.WriteString(tty, keys); err != nil {
			t.Fatal(err)
		}
	}
	state := func(format string) string {
		out, _ := m.run("display-message", "-p", "-t", id+":0", format)
		return out
	}
	attached := func(target string) bool {
		out, _ := m.run("list-clients", "-F", "#{session_name}")
		return out == target
	}
	waitFor(t, func() bool { return attached(id) && state("#{pane_height}") == "26" })
	if state("#{history_limit}") != "100000" {
		t.Fatal("history limit not applied at pane creation")
	}
	write("\x1b[<64;5;4M")
	waitFor(t, func() bool { return state("#{scroll_position}") == "3" })
	write("\x07" + "2")
	waitFor(t, func() bool { return attached(other) })
	// An empty history must not trap the next shell command in copy mode.
	write("\x1b[<64;5;4Mprobe")
	waitFor(t, func() bool {
		out, _ := m.run("capture-pane", "-p", "-t", other+":0")
		return strings.Contains(out, "probe")
	})
	write("\x07" + "1")
	waitFor(t, func() bool { return attached(id) })
	if state("#{scroll_position}") != "3" {
		t.Fatal("lost scroll position on switch")
	}
	write("\x1b[<0;1;4M\x1b[<32;6;4M\x1b[<0;6;4m")
	waitFor(t, func() bool { return state("#{selection_present}:#{selection_active}") == "1:0" })
	waitFor(t, func() bool {
		out, _ := m.run("show-buffer", "-b", "sk-primary")
		return out == "line-"
	})
	if out, _ := m.run("show-buffer"); out != "" {
		t.Fatalf("drag overwrote explicit copy: %s", out)
	}
	write("\x07c")
	waitFor(t, func() bool { return state("#{pane_in_mode}") == "0" })
	if got, err := m.run("show-buffer"); err != nil || got != "line-" {
		t.Fatalf("wrong selection %q %v", got, err)
	}
	write("\x1b[<64;5;4M")
	waitFor(t, func() bool { return state("#{pane_in_mode}") == "1" })
	write("\x1b[<65;5;4M")
	waitFor(t, func() bool { return state("#{pane_in_mode}") == "0" })
	// A later selection changes the middle-button buffer only, including
	// over SSH where there is no local X11 or Wayland clipboard.
	write("\x1b[<0;1;5M\x1b[<32;5;5M\x1b[<0;5;5m")
	waitFor(t, func() bool {
		out, _ := m.run("show-buffer", "-b", "sk-primary")
		return out == "line"
	})
	write("\x1b[<1;6;5M\x1b[<1;6;5m")
	waitFor(t, func() bool {
		out, _ := m.run("capture-pane", "-p", "-t", id+":0")
		return strings.HasSuffix(out, "\nline")
	})
	write("\x07v")
	waitFor(t, func() bool {
		out, _ := m.run("capture-pane", "-p", "-t", id+":0")
		return strings.HasSuffix(out, "\nlineline-")
	})
	write("\x07M")
	waitFor(t, func() bool { return state("#{mouse}") == "0" })
	write("\x07M")
	waitFor(t, func() bool { return state("#{mouse}") == "1" })
}

// Exercise the actual tmux bindings without touching the desktop clipboard.
func TestManagedPrimaryAndClipboard(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("X11 clipboard helper")
	}
	dir := t.TempDir()
	t.Setenv("DISPLAY", ":fixture")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	helper := `#!/bin/sh
dest="$(dirname "$0")/$2"
case "$3" in
-in) cat > "$dest" ;;
-out) cat "$dest" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "xclip"), []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string { data, _ := os.ReadFile(filepath.Join(dir, name)); return string(data) }
	m := newTestManager(t)
	id := launchFixture(t, m, "primary", "history")
	cmd := m.command("attach-session", "-t", id)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 28, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	go io.Copy(io.Discard, tty)
	waitFor(t, func() bool {
		out, _ := m.run("display-message", "-p", "-t", id+":0", "#{session_attached}:#{pane_height}")
		return out == "1:26"
	})
	send := func(s string) {
		t.Helper()
		if _, err := io.WriteString(tty, s); err != nil {
			t.Fatal(err)
		}
	}
	send("\x1b[<0;1;4M\x1b[<32;6;4M\x1b[<0;6;4m")
	waitFor(t, func() bool { return read("primary") == "line-" })
	if read("clipboard") != "" {
		t.Fatal("drag overwrote clipboard")
	}
	send("\x1b[2;5~") // Ctrl+Insert
	waitFor(t, func() bool { return read("clipboard") == "line-" })
	send("\x1b[<0;1;5M\x1b[<32;5;5M\x1b[<0;5;5m")
	waitFor(t, func() bool { return read("primary") == "line" })
	send("\x1b[<1;6;5M\x1b[<1;6;5m")
	waitFor(t, func() bool {
		out, _ := m.run("capture-pane", "-p", "-t", id+":0")
		return strings.HasSuffix(out, "\nline")
	})
	for _, step := range []struct{ keys, want string }{
		{"\x1bv", "lineline-"},
		{"\x1b[2;2~", "lineline-line-"},
	} {
		send(step.keys)
		waitFor(t, func() bool {
			out, _ := m.run("capture-pane", "-p", "-t", id+":0")
			return strings.HasSuffix(out, "\n"+step.want)
		})
	}
	if read("clipboard") != "line-" {
		t.Fatal("PRIMARY paste replaced explicit copy")
	}
}
