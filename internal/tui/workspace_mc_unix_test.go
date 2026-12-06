//go:build !windows

package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	workspacepkg "github.com/mirivlad/sshkeeper/internal/workspace"
)

type mcTestProcess struct {
	cmd *exec.Cmd
	tty *os.File
}

func (p *mcTestProcess) Read(b []byte) (int, error)  { return p.tty.Read(b) }
func (p *mcTestProcess) Write(b []byte) (int, error) { return p.tty.Write(b) }
func (p *mcTestProcess) Resize(w, h int) error {
	return pty.Setsize(p.tty, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)})
}
func (p *mcTestProcess) Wait() error  { return p.cmd.Wait() }
func (p *mcTestProcess) Kill() error  { return p.cmd.Process.Kill() }
func (p *mcTestProcess) Close() error { return p.tty.Close() }

func TestWorkspaceRealMidnightCommanderQuit(t *testing.T) {
	binary, err := exec.LookPath("mc")
	if err != nil {
		t.Skip("Midnight Commander not installed")
	}
	for _, mouse := range []bool{false, true} {
		name := "F10"
		if mouse {
			name = "mouse"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			cfg := filepath.Join(home, ".config", "mc")
			if err := os.MkdirAll(cfg, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg, "ini"), []byte("[Midnight-Commander]\nconfirm_exit=false\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(binary, "-x", "-u")
			cmd.Dir = home
			cmd.Env = append(os.Environ(), "TERM=xterm-256color", "LANG=C", "LC_ALL=C", "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_DATA_HOME="+filepath.Join(home, ".local", "share"), "XDG_CACHE_HOME="+filepath.Join(home, ".cache"))
			tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
			if err != nil {
				t.Fatal(err)
			}
			session := workspacepkg.New("mc", &mcTestProcess{cmd, tty}, 80, 24)
			t.Cleanup(func() {
				_ = session.Close()
				select {
				case <-session.Done():
				case <-time.After(2 * time.Second):
				}
			})
			m := New(nil)
			m.width, m.height = 81, 26
			m.workspaceActive = 1
			m.workspaceSessions = []*workspacepkg.Session{session}
			deadline := time.Now().Add(5 * time.Second)
			var x, y int
			for {
				rows := strings.Split(ansi.Strip(session.Render()), "\n")
				found := false
				for i, line := range rows {
					if col := strings.LastIndex(line, "Quit"); col >= 0 && i == 23 {
						x, y = col+1, i+1
						found = true
						break
					}
				}
				if found && (!mouse || session.MouseReporting()) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("mc not ready (mouse reporting=%v):\n%s", session.MouseReporting(), session.Render())
				}
				time.Sleep(10 * time.Millisecond)
			}
			if mouse {
				m.Update(tea.MouseMsg(tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}))
				m.Update(tea.MouseMsg(tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}))
			} else {
				m.Update(tea.KeyMsg{Type: tea.KeyF10})
			}
			select {
			case <-session.Done():
				if _, err := session.Exited(); err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("mc did not exit via %s:\n%s", name, session.Render())
			}
		})
	}
}
