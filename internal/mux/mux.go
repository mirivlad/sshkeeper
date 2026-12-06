// Package mux owns an isolated tmux server for SSHKeeper sessions.
// The dashboard is outside tmux; attaching hands the entire TTY to tmux.
package mux

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"github.com/mirivlad/sshkeeper/internal/i18n"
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
	Tab        int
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
		prefix = "C-b"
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
		{"set-option", "-t", target(id), "status", "on"},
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
	if err = m.EnsureTabs(); err != nil {
		return err
	}
	if err = m.configureKeys(id); err != nil {
		return err
	}
	success = true
	return nil
}
func (m *Manager) configureKeys(id string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	nav := func(direction string) string {
		return shellQuote(strings.ReplaceAll(exe, "#", "##")) + " __mux-nav " + shellQuote(m.Socket) + " #{q:client_name} #{q:session_name} " + direction
	}

	commands := [][]string{
		{"set-option", "-g", "prefix", m.Prefix},
		{"set-option", "-t", target(id), "prefix", m.Prefix},
		{"unbind-key", "-a", "-T", "root"},
		{"unbind-key", "-a", "-T", "prefix"},
		{"bind-key", "-T", "prefix", m.Prefix, "send-prefix"},
		{"bind-key", "-T", "prefix", "0", "detach-client"},
		{"bind-key", "-T", "prefix", "m", "detach-client"},
		{"bind-key", "-T", "prefix", "[", "copy-mode"},
	}
	for _, key := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "Left", "Right"} {
		commands = append(commands, []string{"bind-key", "-T", "prefix", key, "run-shell", "-b", nav(key)})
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
		out, err = m.run("list-sessions", "-F", "#{session_name}|#{@sk_alias}|#{@sk_profile}|#{@sk_keep}|#{pane_dead}|#{pane_dead_status}|#{session_created}|#{@sk_exit_status}|#{@sk_tab}|END")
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
		if len(fields) != 10 || !validID(fields[0]) {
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
		tab, _ := strconv.Atoi(fields[8])
		result = append(result, Session{ID: fields[0], Tab: tab, Alias: string(alias), ProfileID: profile, Keep: fields[3] == "1", Dead: fields[4] == "1" || (fields[7] != "" && fields[7] != "0"), ExitStatus: status, StartedAt: time.Unix(started, 0)})
	}
	// Keep the per-profile numbering stable across refreshes.
	sort.Slice(result, func(i, j int) bool {
		if result[i].Tab != result[j].Tab {
			if result[i].Tab == 0 {
				return false
			}
			if result[j].Tab == 0 {
				return true
			}
			return result[i].Tab < result[j].Tab
		}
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
	if err := m.EnsureTabs(); err != nil {
		return err
	}
	if s, err := m.Find(id); err != nil {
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
	} else if s.Dead {
		return fmt.Errorf("session has ended")
	}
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

// Find returns the exact session, not a prefix match or a new connection.
func (m *Manager) Find(id string) (Session, error) {
	if !validID(id) {
		return Session{}, fmt.Errorf("invalid session ID")
	}
	items, err := m.List()
	if err != nil {
		return Session{}, err
	}
	for _, s := range items {
		if s.ID == id {
			return s, nil
		}
	}
	return Session{}, fmt.Errorf("session no longer exists")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'"+string(rune(34))+"'"+string(rune(34))+"'") + "'"
}

// EnsureTabs assigns stable numbers (including restored pre-0.8.15 sessions)
// and configures the native tmux status line, without enabling mouse capture.
func (m *Manager) EnsureTabs() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe = strings.ReplaceAll(exe, "#", "##")
	items, err := m.List()
	if err != nil || len(items) == 0 {
		return err
	}
	used := map[int]bool{}
	for i := range items {
		if items[i].Tab > 0 && !used[items[i].Tab] {
			used[items[i].Tab] = true
		} else {
			items[i].Tab = 0
		}
	}
	for i := range items {
		s := &items[i]
		if s.Tab == 0 {
			n := 1
			for used[n] {
				n++
			}
			used[n] = true
			s.Tab = n
			if _, err = m.run("set-option", "-t", s.ID, "@sk_tab", strconv.Itoa(n)); err != nil {
				return err
			}
		}
	}
	// Each numeric slot is rendered in its stable order. Conditional loops
	// remove dead/closed panes immediately without reusing a stale status row.
	for _, s := range items {
		title := strings.Map(func(r rune) rune {
			if r < 32 || r == 127 || r == '#' || r == '|' || r == ',' || r == '{' || r == '}' {
				return '_'
			}
			return r
		}, s.Alias)
		if len([]rune(title)) > 24 {
			title = string([]rune(title)[:24]) + "…"
		}
		if _, err = m.run("set-option", "-t", s.ID, "@sk_title", title); err != nil {
			if _, findErr := m.Find(s.ID); findErr != nil {
				continue
			}
			return err
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Tab < items[j].Tab })
	for _, s := range items {
		format := "#[align=left]#[fg=colour250,bg=colour238] 0 " + i18n.T("Servers", "Серверы") + " #[default] "
		for _, tab := range items {
			style := "#[fg=colour250#,bg=colour238]"
			if tab.ID == s.ID {
				style = "#[fg=colour16#,bg=colour114]"
			}
			format += fmt.Sprintf("#{S:#{?#{&&:#{==:#{@sk_tab},%d},#{&&:#{==:#{pane_dead},0},#{==:#{@sk_exit_status},}}},%s #{@sk_tab} #{@sk_title} #[default] ,}}", tab.Tab, style)
		}
		commands := [][]string{
			{"set-option", "-t", s.ID, "prefix", m.Prefix},
			{"set-option", "-t", s.ID, "status", "on"},
			{"set-option", "-t", s.ID, "status-position", "top"},
			{"set-option", "-t", s.ID, "status-style", "bg=colour236,fg=colour250"},
			{"set-option", "-t", s.ID, "status-interval", "1"},
			{"set-option", "-t", s.ID, "status-format[0]", format},
			{"set-hook", "-t", s.ID, "pane-died", "run-shell -b " + tmuxQuote(shellQuote(exe)+" __mux-detach "+shellQuote(m.Socket)+" "+s.ID)},
		}
		for _, args := range commands {
			if _, err = m.run(args...); err != nil {
				if _, findErr := m.Find(s.ID); findErr != nil {
					break
				}
				return err
			}
		}
	}

	return nil
}

// Navigate is called by the tmux key table. Only a client currently attached
// to this isolated server is accepted. Dead sessions are never switch targets.
func (m *Manager) Navigate(client, current, direction string) error {
	if !strings.HasPrefix(m.Socket, "sshkeeper-new-arc-") || len(m.Socket) != len("sshkeeper-new-arc-")+16 || !validID(current) {
		return fmt.Errorf("invalid managed navigation")
	}
	clients, err := m.run("list-clients", "-F", "#{client_name}|#{session_name}")
	if err != nil {
		return err
	}
	found := false
	for _, line := range strings.Split(clients, "\n") {
		if line == client+"|"+current {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("managed client is no longer attached")
	}
	items, err := m.List()
	if err != nil {
		return err
	}
	var live []Session
	for _, s := range items {
		if !s.Dead {
			live = append(live, s)
		}
	}
	if len(live) == 0 {
		return nil
	}
	index := -1
	for i, s := range live {
		if s.ID == current {
			index = i
			break
		}
	}
	next := -1
	switch direction {
	case "Left":
		if index < 0 {
			next = len(live) - 1
		} else {
			next = (index - 1 + len(live)) % len(live)
		}
	case "Right":
		next = (index + 1) % len(live)
	default:
		n, err := strconv.Atoi(direction)
		if err != nil || n < 1 || n > 9 {
			return fmt.Errorf("invalid tab")
		}
		for i, s := range live {
			if s.Tab == n {
				next = i
				break
			}
		}
	}
	if next < 0 || next >= len(live) {
		return nil
	}
	if live[next].ID == current {
		return nil
	}
	_, err = m.run("switch-client", "-c", client, "-t", live[next].ID)
	return err
}

func (m *Manager) FailureLog(id string) (string, error) {
	s, err := m.Find(id)
	if err != nil {
		return "", err
	}
	if !s.Dead {
		return "", fmt.Errorf("session is still active")
	}
	return m.run("capture-pane", "-p", "-S", "-", "-t", id+":0")
}

// tmuxQuote protects the command as one tmux argument.
func tmuxQuote(s string) string { return strconv.Quote(s) }
func (m *Manager) DetachFailed(id string) {
	if !validID(id) || !strings.HasPrefix(m.Socket, "sshkeeper-new-arc-") {
		return
	}
	if s, err := m.Find(id); err == nil && s.Dead {
		// No-client errors are harmless and must not enter another live pane.
		_, _ = m.run("detach-client", "-s", id)
	}
}
