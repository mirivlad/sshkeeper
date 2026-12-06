package tui

import (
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
