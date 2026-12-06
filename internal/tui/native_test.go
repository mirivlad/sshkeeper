package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mirivlad/sshkeeper/internal/model"
	"github.com/mirivlad/sshkeeper/internal/native"
)

func TestNativeWorkspaceLaunchAndSessionCount(t *testing.T) {
	old := OpenNativeSession
	t.Cleanup(func() { OpenNativeSession = old })
	done := make(chan struct{})
	OpenNativeSession = func(alias string) (*native.Session, error) {
		return &native.Session{ID: "native1", Alias: alias, Done: done}, nil
	}
	server := &model.Server{ID: 1, Alias: "web", Host: "localhost", Port: 22, AuthMethod: model.AuthKey}
	m := New([]*model.Server{server})
	m.width, m.height = 80, 24
	_, cmd := m.update(connectRequestMsg{server: server})
	if cmd == nil {
		t.Fatal("native launcher not requested")
	}
	_, watch := m.update(cmd())
	if m.workspaceActive != 0 || len(m.workspaceSessions) != 0 || m.workspaceSessionCount("web") != 1 {
		t.Fatal("native connection activated embedded terminal")
	}
	state := m.State()
	restored := New([]*model.Server{server})
	restored.Restore(state)
	if restored.workspaceSessionCount("web") != 1 {
		t.Fatal("session not preserved across dashboard restart")
	}
	close(done)
	m.Update(watch())
	if m.workspaceSessionCount("web") != 0 {
		t.Fatal("closed native session still counted")
	}
}

func TestNativeWorkspaceFallbackUsesCurrentTerminal(t *testing.T) {
	old := OpenNativeSession
	t.Cleanup(func() { OpenNativeSession = old })
	OpenNativeSession = func(string) (*native.Session, error) { return nil, native.ErrUnavailable }
	server := &model.Server{ID: 1, Alias: "web", Host: "localhost", Port: 22, AuthMethod: model.AuthKey}
	m := New([]*model.Server{server})
	_, cmd := m.update(connectRequestMsg{server: server})
	m.update(cmd())
	if m.Result() == nil || m.Result().Action != "connect" || m.Result().Server != server {
		t.Fatal("no direct handoff")
	}
}

func TestNativeSidebarAndSeparateManagementMenuClickable(t *testing.T) {
	old := OpenNativeSession
	t.Cleanup(func() { OpenNativeSession = old })
	OpenNativeSession = func(string) (*native.Session, error) { return nil, native.ErrUnavailable }
	server := &model.Server{ID: 1, Alias: "web", Host: "localhost", Port: 22, AuthMethod: model.AuthKey}
	m := New([]*model.Server{server})
	m.width, m.height = 80, 24
	view := ansi.Strip(m.View())
	if !strings.Contains(view, nativeMenuLabel()) || !strings.Contains(view, "Edit profile") || !strings.Contains(view, "Connect") {
		t.Fatalf("missing sidebar or menu:\n%s", view)
	}
	// Find actual rendered row, but click by cell coordinates rather than byte offsets.
	lines := strings.Split(view, "\n")
	found := false
	for y, line := range lines {
		x := strings.Index(line, "Edit profile")
		if x >= 0 {
			m.Update(tea.MouseMsg(tea.MouseEvent{X: ansi.StringWidth(line[:x]), Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}))
			found = true
			break
		}
	}
	if !found || m.screen != screenForm || m.form == nil {
		t.Fatal("sidebar edit click did not open form")
	}
	m.screen = screenList
	m.form = nil
	m.Update(tea.MouseMsg(tea.MouseEvent{X: 1, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}))
	if m.screen != screenManageMenu {
		t.Fatal("menu click did not open separate menu")
	}
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "Create port forward") {
		t.Fatal("creation action missing from menu")
	}
	found = false
	for y, line := range strings.Split(view, "\n") {
		x := strings.Index(line, "Add server")
		if x >= 0 {
			m.Update(tea.MouseMsg(tea.MouseEvent{X: ansi.StringWidth(line[:x]), Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}))
			found = true
			break
		}
	}
	if !found || m.screen != screenForm {
		t.Fatal("menu add click did not open form")
	}
}
