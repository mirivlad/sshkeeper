// Package native launches SSH in the user's real terminal, not an emulator
// embedded in the management interface.
package native

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mirivlad/sshkeeper/internal/config"
	"github.com/mirivlad/sshkeeper/internal/model"
)

var ErrUnavailable = errors.New("no supported local terminal launcher")

type Request struct {
	Debug    bool
	SSH      config.SSHConfig
	Target   *model.Server
	Profiles map[int64]*model.Server
	Secrets  map[string]string
}

func SecretKey(alias, kind string) string { return alias + "\x00" + kind }

type Session struct {
	ID    string
	Alias string
	Done  <-chan struct{}
}

type LaunchSpec struct {
	Binary string
	Args   []string
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
func shellCommand(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = quote(a)
	}
	return strings.Join(quoted, " ")
}

func launchSpec(kind, executable, socket, alias string) (LaunchSpec, error) {
	argv := []string{executable, "__native-session", socket}
	title := "SSH · " + strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, alias)
	switch kind {
	case "xfce4-terminal":
		return LaunchSpec{kind, []string{"--tab", "--title=" + title, "--command=" + shellCommand(argv)}}, nil
	case "gnome-terminal":
		return LaunchSpec{kind, append([]string{"--tab", "--title=" + title, "--"}, argv...)}, nil
	case "konsole":
		return LaunchSpec{kind, append([]string{"--new-tab", "-p", "tabtitle=" + title, "-e"}, argv...)}, nil
	case "kitty":
		return LaunchSpec{kind, append([]string{"@", "launch", "--type=tab", "--tab-title", title}, argv...)}, nil
	case "xterm", "x-terminal-emulator", "zutty", "alacritty":
		return LaunchSpec{kind, append([]string{"-e"}, argv...)}, nil
	case "terminal.app":
		// Terminal.app's native AppleScript do script creates a real terminal
		// window. No System Events accessibility permissions are required.
		return LaunchSpec{"osascript", []string{"-e", "on run argv", "-e", "tell application \"Terminal\" to do script (item 1 of argv)", "-e", "tell application \"Terminal\" to activate", "-e", "end run", shellCommand(argv)}}, nil
	default:
		return LaunchSpec{}, ErrUnavailable
	}
}

// Detect the actual local terminal where possible. The override selects a
// supported executable by name, never an arbitrary shell command.
func detectTerminal() string {
	if v := os.Getenv("SSHKEEPER_TERMINAL"); v != "" {
		if v == "current" {
			return ""
		}
		return v
	}
	if runtime.GOOS == "darwin" && os.Getenv("SSH_CONNECTION") == "" && os.Getenv("TERM_PROGRAM") == "Apple_Terminal" {
		return "terminal.app"
	}
	if runtime.GOOS != "linux" || os.Getenv("SSH_CONNECTION") != "" || (os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "") {
		return ""
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" && os.Getenv("KITTY_LISTEN_ON") != "" {
		return "kitty"
	}
	if os.Getenv("KONSOLE_VERSION") != "" {
		return "konsole"
	}
	if os.Getenv("GNOME_TERMINAL_SCREEN") != "" {
		return "gnome-terminal"
	}
	// XFCE doesn't consistently expose a terminal-specific environment variable.
	for pid := os.Getppid(); pid > 1; {
		name, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		for _, kind := range []string{"xfce4-terminal", "gnome-terminal", "konsole", "xterm", "zutty", "alacritty"} {
			if strings.TrimSpace(string(name)) == kind || strings.HasPrefix(filepath.Base(exe), kind) {
				return kind
			}
		}
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			break
		}
		end := strings.LastIndex(string(stat), ")")
		if end < 0 {
			break
		}
		var parent int
		var state string
		if _, err = fmt.Sscan(string(stat[end+1:]), &state, &parent); err != nil || parent >= pid {
			break
		}
		pid = parent
	}
	if os.Getenv("XDG_CURRENT_DESKTOP") != "" && strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), "xfce") {
		if _, err := exec.LookPath("xfce4-terminal"); err == nil {
			return "xfce4-terminal"
		}
	}
	if _, err := exec.LookPath("x-terminal-emulator"); err == nil {
		return "x-terminal-emulator"
	}
	return ""
}

func Available() bool {
	if runtime.GOOS == "windows" {
		return false
	}
	kind := detectTerminal()
	if kind == "" {
		return false
	}
	spec, err := launchSpec(kind, "sshkeeper", "socket", "")
	if err != nil {
		return false
	}
	_, err = exec.LookPath(spec.Binary)
	return err == nil
}

const launchTimeout = 20 * time.Second
