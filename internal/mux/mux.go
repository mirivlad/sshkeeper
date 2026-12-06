// Package mux owns an isolated tmux server for SSHKeeper sessions.
// The dashboard is outside tmux; attaching hands the entire TTY to tmux.
package mux

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Session struct {
	ID         string
	Alias      string
	ProfileID  int64
	Keep       bool
	Dead       bool
	ExitStatus string
	StartedAt  time.Time
}

type Manager struct {
	Socket string
	Prefix string
}

func New(dataDir string) *Manager {
	abs, _ := filepath.Abs(dataDir)
	sum := sha256.Sum256([]byte(abs))
	prefix := os.Getenv("SSHKEEPER_PREFIX")
	if prefix == "" {
		prefix = "C-]"
	}
	return &Manager{Socket: "sshkeeper-new-arc-" + hex.EncodeToString(sum[:8]), Prefix: prefix}
}
func Available() bool {
	if runtime.GOOS == "windows" {
		return false
	}
	out, err := exec.Command("tmux", "-V").Output()
	if err != nil {
		return false
	}
	version := strings.TrimPrefix(strings.TrimSpace(string(out)), "tmux ")
	version = strings.TrimPrefix(version, "next-")
	var major, minor int
	n, _ := fmt.Sscanf(version, "%d.%d", &major, &minor)
	return n == 2 && (major > 3 || (major == 3 && minor >= 3))
}
func (m *Manager) command(args ...string) *exec.Cmd {
	cmd := exec.Command("tmux", append([]string{"-L", m.Socket, "-f", "/dev/null"}, args...)...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TMUX=") && !strings.HasPrefix(v, "TMUX_PANE=") && !strings.HasPrefix(v, "TMUX_TMPDIR=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	return cmd
}
func (m *Manager) run(args ...string) (string, error) {
	out, err := m.command(args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("tmux %s: %s (%w)", args[0], strings.TrimSpace(string(out)), err)
	}
	return strings.TrimSpace(string(out)), nil
}
func validID(id string) bool {
	if !strings.HasPrefix(id, "sk-") || len(id) != 35 {
		return false
	}
	_, err := hex.DecodeString(id[3:])
	return err == nil
}
func target(id string) string { return id }
func (m *Manager) NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "sk-" + hex.EncodeToString(b[:]), nil
}
func (m *Manager) Launch(id, alias string, profileID int64, executable, socket string) error {
	if !validID(id) {
		return fmt.Errorf("invalid session ID")
	}
	// Start child blocked on one-use handoff while configuring the session.
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	title := strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, alias)
	if title == "" {
		title = "SSH"
	}
	// screen-256color has broad remote terminfo availability and supports
	// the capabilities used by tmux. Keep the system's outer TERM untouched.
	args := []string{"start-server", ";", "set-option", "-g", "default-terminal", "screen-256color", ";", "new-session", "-d", "-s", id, "-n", title, "-c", cwd}
	// tmux server may outlive the invoking shell; refresh relevant environment
	// for every launch, including an explicitly absent agent socket.
	for _, key := range []string{"PATH", "HOME", "SSH_AUTH_SOCK", "SSH_AGENT_PID", "LANG", "LC_ALL", "LC_CTYPE", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "DISPLAY", "WAYLAND_DISPLAY", "DBUS_SESSION_BUS_ADDRESS", "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE"} {
		if value, ok := os.LookupEnv(key); ok {
			args = append(args, "-e", key+"="+value)
		} else {
			args = append(args, "-e", key)
		}
	}
	args = append(args, executable, "__mux-session", socket)
	if _, err = m.run(args...); err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = m.Close(id)
		}
	}()
	// Configure only our dedicated server; never load the user's tmux config.
	commands := [][]string{
		{"set-option", "-t", target(id), "@sk_alias", base64.RawStdEncoding.EncodeToString([]byte(alias))},
		{"set-option", "-t", target(id), "@sk_profile", strconv.FormatInt(profileID, 10)},
		{"set-option", "-t", target(id), "@sk_keep", "0"},
		{"set-option", "-t", target(id), "mouse", "off"},
		{"set-option", "-t", target(id), "status", "off"},
		{"set-option", "-t", target(id), "detach-on-destroy", "on"},
		{"set-option", "-t", target(id), "prefix", m.Prefix},
		{"set-option", "-t", target(id), "prefix2", "None"},
		{"set-window-option", "-t", target(id) + ":0", "remain-on-exit", "failed"},
		{"set-window-option", "-t", target(id) + ":0", "automatic-rename", "off"},
	}
	for _, args := range commands {
		if _, err = m.run(args...); err != nil {
			return err
		}
	}
	if err = m.configureKeys(id); err != nil {
		return err
	}
	success = true
	return nil
}
func (m *Manager) configureKeys(id string) error {
	commands := [][]string{
		{"set-option", "-t", target(id), "prefix", m.Prefix},
		{"unbind-key", "-a", "-T", "root"},
		{"unbind-key", "-a", "-T", "prefix"},
		{"bind-key", "-T", "prefix", m.Prefix, "send-prefix"},
		{"bind-key", "-T", "prefix", "0", "detach-client"},
		{"bind-key", "-T", "prefix", "m", "detach-client"},
		{"bind-key", "-T", "prefix", "[", "copy-mode"},
	}
	for _, args := range commands {
		if _, err := m.run(args...); err != nil {
			return err
		}
	}
	return nil
}
func (m *Manager) List() ([]Session, error) {
	// A missing isolated server simply means no sessions are running.
	var out string
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		out, err = m.run("list-sessions", "-F", "#{session_name}|#{@sk_alias}|#{@sk_profile}|#{@sk_keep}|#{pane_dead}|#{pane_dead_status}|#{session_created}|#{@sk_exit_status}|END")
		// The last pane may exit while tmux is accepting the list client.
		if err == nil || (!strings.Contains(err.Error(), "server exited unexpectedly") && !strings.Contains(err.Error(), "lost server")) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err != nil {
		if strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "No such file or directory") || strings.Contains(err.Error(), "no sessions") {
			return nil, nil
		}
		return nil, err
	}
	var result []Session
	for _, line := range strings.Split(out, "\n") {
		// tmux may sanitize control characters after a non-UTF8 client
		// attaches. A printable separator is safe; aliases are base64.
		fields := strings.Split(line, "|")
		if len(fields) != 9 || !validID(fields[0]) {
			continue
		}
		alias, err := base64.RawStdEncoding.DecodeString(fields[1])
		if err != nil || len(alias) == 0 {
			continue
		}
		profile, _ := strconv.ParseInt(fields[2], 10, 64)
		started, _ := strconv.ParseInt(fields[6], 10, 64)
		status := fields[5]
		if fields[7] != "" {
			status = fields[7]
		}
		if fields[4] == "1" && status == "" {
			status = "?"
		}
		result = append(result, Session{ID: fields[0], Alias: string(alias), ProfileID: profile, Keep: fields[3] == "1", Dead: fields[4] == "1", ExitStatus: status, StartedAt: time.Unix(started, 0)})
	}
	// Keep the per-profile numbering stable across refreshes.
	sort.Slice(result, func(i, j int) bool {
		if result[i].StartedAt.Equal(result[j].StartedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].StartedAt.Before(result[j].StartedAt)
	})
	return result, nil
}
func (m *Manager) Attach(id string) error {
	if !validID(id) {
		return fmt.Errorf("invalid session ID")
	}
	// Reconfigure restored sessions too (the user may have changed prefix).
	if err := m.configureKeys(id); err != nil {
		if items, listErr := m.List(); listErr == nil {
			found := false
			for _, s := range items {
				if s.ID == id {
					found = true
				}
			}
			if !found {
				return nil
			}
		}
		return err
	}
	cmd := m.command("attach-session", "-t", target(id))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if err != nil {
		if items, listErr := m.List(); listErr == nil {
			found := false
			for _, s := range items {
				if s.ID == id {
					found = true
				}
			}
			if !found {
				return nil
			}
		}
	}
	return err
}
func (m *Manager) SetKeep(id string, keep bool) error {
	if !validID(id) {
		return fmt.Errorf("invalid session ID")
	}
	value := "0"
	if keep {
		value = "1"
	}
	_, err := m.run("set-option", "-t", target(id), "@sk_keep", value)
	return err
}
func (m *Manager) Close(id string) error {
	if !validID(id) {
		return fmt.Errorf("invalid session ID")
	}
	_, err := m.run("kill-session", "-t", target(id))
	if err != nil && (strings.Contains(err.Error(), "no such session") || strings.Contains(err.Error(), "can't find session") || strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "No such file or directory")) {
		return nil
	}
	return err
}
func (m *Manager) CloseTransient() error {
	sessions, err := m.List()
	if err != nil {
		return err
	}
	for _, s := range sessions {
		if !s.Keep || s.Dead {
			if err = m.Close(s.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// RecordExit is called by the SSH child only after it has cleaned up SSH
// resources. tmux 3.4 can lose the exit status if the PTY reaches EOF first,
// so preserve it explicitly on our own private socket.
func RecordExit(code int) error {
	sock, _, ok := strings.Cut(os.Getenv("TMUX"), ",")
	if !ok || !strings.HasPrefix(filepath.Base(sock), "sshkeeper-new-arc-") {
		return fmt.Errorf("not a managed tmux child")
	}
	pane := os.Getenv("TMUX_PANE")
	if !strings.HasPrefix(pane, "%") {
		return fmt.Errorf("missing managed pane")
	}
	run := func(args ...string) (string, error) {
		out, err := exec.Command("tmux", append([]string{"-S", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	id, err := run("display-message", "-p", "-t", pane, "#{session_name}")
	if err != nil || !validID(id) {
		return fmt.Errorf("cannot identify managed session")
	}
	if code == 0 {
		// On tmux 3.4, EOF can arrive before SIGCHLD. Explicitly disable
		// retention for a known clean exit, so the attached client returns.
		_, err = run("set-window-option", "-t", id+":0", "remain-on-exit", "off")
		return err
	}
	_, err = run("set-option", "-t", id, "@sk_exit_status", strconv.Itoa(code))
	if err != nil {
		return err
	}
	_, err = run("set-window-option", "-t", id+":0", "remain-on-exit", "on")
	return err
}
