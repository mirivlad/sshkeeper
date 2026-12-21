package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/mirivlad/sshkeeper/internal/model"
	"github.com/mirivlad/sshkeeper/internal/mux"
)

func TestManagedSidebarSessionActions(t *testing.T) {
	oldList, oldKeep, oldClose := ManagedSessions, SetManagedKeep, CloseManagedSession
	t.Cleanup(func() { ManagedSessions, SetManagedKeep, CloseManagedSession = oldList, oldKeep, oldClose })
	items := []mux.Session{{ID: "first", ProfileID: 5, Alias: "web"}, {ID: "second", ProfileID: 5, Alias: "web", Keep: true}, {ID: "other", ProfileID: 8, Alias: "other"}}
	ManagedSessions = func() ([]mux.Session, error) { return items, nil }
	keptID := ""
	kept := false
	SetManagedKeep = func(id string, keep bool) error { keptID, kept = id, keep; return nil }
	CloseManagedSession = func(id string) error { return nil }
	server := &model.Server{ID: 5, Alias: "web", Host: "localhost", Port: 22, AuthMethod: model.AuthAgent}
	m := New([]*model.Server{server})
	m.width, m.height = 120, 40
	m.SetManagedSessions(items)
	if m.workspaceSessionCount("web") != 2 {
		t.Fatal("wrong session count")
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "[ ] Keep session 1") || !strings.Contains(view, "[x] Keep session 2") || strings.Contains(view, "Keep session 3") {
		t.Fatalf("incorrect session rows:\n%s", view)
	}
	for _, a := range m.profileActions(server) {
		if a.id == "mux_keep" && a.sessionID == "first" {
			_, cmd := m.runDetailAction(server, a)
			if cmd == nil {
				t.Fatal("keep toggle missing")
			}
			cmd()
		}
	}
	if keptID != "first" || !kept {
		t.Fatal("wrong persistence toggle")
	}
	m.requestQuit()
	if m.confirm == nil || !strings.Contains(m.confirm.consequence, "2 sessions will close, 1 will remain active") {
		t.Fatalf("wrong exit policy: %+v", m.confirm)
	}
	m = New([]*model.Server{server})
	m.width, m.height = 120, 40
	m.SetManagedSessions(items)
	for _, a := range m.profileActions(server) {
		if a.id == "mux_attach" && a.sessionID == "second" {
			m.runDetailAction(server, a)
		}
	}
	if m.Result() == nil || m.Result().SessionID != "second" || m.Result().Action != "mux_attach" {
		t.Fatal("attach did not target exact session")
	}
	m = New([]*model.Server{server})
	m.update(connectRequestMsg{server: server})
	if m.Result() == nil || m.Result().Action != "mux_open" {
		t.Fatal("new connection did not use mux")
	}
}

func TestManagedKeyboardNavigation(t *testing.T) {
	old := ManagedSessions
	oldLog := ManagedFailureLog
	t.Cleanup(func() { ManagedSessions = old; ManagedFailureLog = oldLog })
	items := []mux.Session{{ID: "one", Alias: "web", ProfileID: 5, Tab: 1}, {ID: "two", Alias: "web", ProfileID: 5, Tab: 2}, {ID: "dead", Alias: "web", ProfileID: 5, Tab: 3, Dead: true, ExitStatus: "255"}}
	ManagedSessions = func() ([]mux.Session, error) { return items, nil }
	ManagedFailureLog = func(string) (string, error) { return "Connection closed\nPane is dead (status 255)", nil }
	server := &model.Server{ID: 5, Alias: "web", Host: "localhost", Port: 22, AuthMethod: model.AuthAgent}
	makeModel := func() *tuiModel {
		m := New([]*model.Server{server})
		m.width, m.height = 120, 40
		m.SetManagedSessions(items)
		return m
	}
	m := makeModel()
	for _, want := range []int{1, 2, 3, 0} {
		m.updateList(tea.KeyMsg{Type: tea.KeyTab})
		if m.dashboardFocus != want {
			t.Fatalf("Tab focus %d want %d", m.dashboardFocus, want)
		}
	}
	m.updateList(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.dashboardFocus != 3 {
		t.Fatal("reverse navigation")
	}
	m.updateList(tea.KeyMsg{Type: tea.KeyRight})
	m.updateList(tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != screenSearch {
		t.Fatal("keyboard search inaccessible")
	}
	m = makeModel()
	m.updateList(tea.KeyMsg{Type: tea.KeyShiftTab})
	m.updateList(tea.KeyMsg{Type: tea.KeyRight})
	m.updateList(tea.KeyMsg{Type: tea.KeyRight})
	m.updateList(tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != screenSessionManager {
		t.Fatal("keyboard sessions inaccessible")
	}
	m = makeModel()
	m.updateList(tea.KeyMsg{Type: tea.KeyTab})
	m.updateList(tea.KeyMsg{Type: tea.KeyTab})
	m.updateList(tea.KeyMsg{Type: tea.KeyRight})
	m.updateList(tea.KeyMsg{Type: tea.KeyRight})
	m.updateList(tea.KeyMsg{Type: tea.KeyEnter})
	if m.Result() == nil || m.Result().SessionID != "two" {
		t.Fatal("keyboard tab target incorrect")
	}
	m = makeModel()
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "[1 web]") || !strings.Contains(v, "[2 web]") || strings.Contains(v, "[3 web]") {
		t.Fatal("tabs not shown correctly")
	}
	_, cmd := m.openMuxDiagnostic("dead")
	if cmd == nil || m.screen != screenMuxDiagnostic {
		t.Fatal("failed session did not open diagnostic")
	}
	m.update(cmd())
	v = ansi.Strip(m.View())
	if !strings.Contains(v, "Connection closed") || strings.Contains(v, "Pane is dead") || !strings.Contains(v, "255") {
		t.Fatalf("bad diagnostic view: %s", v)
	}
	m.updateMuxDiagnostic(tea.KeyMsg{Type: tea.KeyEnter})
	if m.Result() == nil || m.Result().Action != "mux_reconnect" || m.Result().SessionID != "dead" {
		t.Fatal("reconnect action incorrect")
	}
}

func TestManagedPrefixNavigationFromDashboard(t *testing.T) {
	old := ManagedSessions
	t.Cleanup(func() { ManagedSessions = old })
	items := []mux.Session{{ID: "first", Tab: 1}, {ID: "dead", Tab: 2, Dead: true}, {ID: "last", Tab: 4}}
	ManagedSessions = func() ([]mux.Session, error) { return items, nil }
	for _, tc := range []struct {
		key           tea.KeyType
		digit, target string
	}{
		{tea.KeyLeft, "", "last"}, {tea.KeyRight, "", "first"},
		{tea.KeyRunes, "4", "last"}, {tea.KeyRunes, "1", "first"},
		{tea.KeyRunes, "2", ""}, {tea.KeyRunes, "0", ""}, {tea.KeyEsc, "", ""},
	} {
		m := New(nil)
		m.width, m.height = 120, 40
		m.SetManagedSessions(items)
		m.update(tea.KeyMsg{Type: tea.KeyCtrlG})
		if !m.dashboardPrefix || !strings.Contains(ansi.Strip(m.View()), "CONTROL") {
			t.Fatal("missing controls")
		}
		m.update(tea.KeyMsg{Type: tc.key, Runes: []rune(tc.digit)})
		if m.dashboardPrefix {
			t.Fatal("prefix should apply to one key")
		}
		got := ""
		if result := m.Result(); result != nil {
			got = result.SessionID
		}
		if got != tc.target {
			t.Fatalf("Ctrl+G %v%s: got %q want %q", tc.key, tc.digit, got, tc.target)
		}
	}
}
