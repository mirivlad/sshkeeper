package tui

import (
	"errors"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/mirivlad/sshkeeper/internal/i18n"
	"github.com/mirivlad/sshkeeper/internal/model"
	"github.com/mirivlad/sshkeeper/internal/mux"
	"github.com/mirivlad/sshkeeper/internal/native"
)

type nativeOpenedMsg struct {
	alias    string
	session  *native.Session
	err      error
	fallback bool
}
type nativeClosedMsg struct{ id string }

func (m *tuiModel) selectedServerByAlias(alias string) *model.Server {
	for _, s := range m.servers {
		if s.Alias == alias {
			return s
		}
	}
	return nil
}
func (m *tuiModel) openNativeSession(alias string) (tea.Model, tea.Cmd) {
	if m.nativeOpening == nil {
		m.nativeOpening = map[string]bool{}
	}
	if m.nativeOpening[alias] {
		return m, nil
	}
	m.nativeOpening[alias] = true
	m.success = i18n.Tf("Opening system terminal for %s…", "Открытие системного терминала для %s…", alias)
	return m, func() tea.Msg {
		session, err := OpenNativeSession(alias)
		if errors.Is(err, native.ErrUnavailable) {
			return nativeOpenedMsg{alias: alias, fallback: true}
		}
		return nativeOpenedMsg{alias: alias, session: session, err: err}
	}
}
func nativeWatchCmd(session *native.Session) tea.Cmd {
	return func() tea.Msg { <-session.Done; return nativeClosedMsg{id: session.ID} }
}

// ManagedSessions is backed by the isolated tmux server in new-arc.
var ManagedSessions func() ([]mux.Session, error)
var SetManagedKeep func(string, bool) error
var CloseManagedSession func(string) error

func managedMode() bool            { return ManagedSessions != nil }
func modernSidebar() bool          { return managedMode() || OpenNativeSession != nil }
func managedSessionsLabel() string { return i18n.T("[Sessions]", "[Сессии]") }

func (m *tuiModel) managedFor(server *model.Server) []mux.Session {
	if server == nil {
		return nil
	}
	var result []mux.Session
	for _, s := range m.runtime.managed {
		if (s.ProfileID > 0 && s.ProfileID == server.ID) || (s.ProfileID == 0 && s.Alias == server.Alias) {
			result = append(result, s)
		}
	}
	return result
}
func (m *tuiModel) SetManagedSessions(sessions []mux.Session) { m.runtime.managed = sessions }
func (m *tuiModel) managedOpen(server *model.Server) (tea.Model, tea.Cmd) {
	m.result = &TUIResult{Server: server, Action: "mux_open"}
	return m, tea.Quit
}

type managedChangedMsg struct{ err error }

func (m *tuiModel) confirmManagedClose(id, alias string) {
	title := i18n.T("Close SSH session?", "Закрыть SSH-сессию?")
	consequence := i18n.T("The remote connection will be terminated.", "Удалённое соединение будет завершено.")
	verb := i18n.T("Close", "Закрыть")
	if s, ok := m.managedSessionByID(id); ok && s.Dead {
		title = i18n.T("Delete failed session?", "Удалить завершённую сессию?")
		consequence = i18n.T("The saved diagnostic output will be removed.", "Сохранённый диагностический вывод будет удалён.")
		verb = i18n.T("Delete", "Удалить")
	}
	m.beginConfirm(confirmState{
		title:       title,
		target:      alias,
		consequence: consequence, verb: verb, parent: m.screen,
		action: func() tea.Cmd { return func() tea.Msg { return managedChangedMsg{err: CloseManagedSession(id)} } },
	})
}
func (m *tuiModel) managedSessionByID(id string) (mux.Session, bool) {
	for _, s := range m.runtime.managed {
		if s.ID == id {
			return s, true
		}
	}
	return mux.Session{}, false
}

func (m *tuiModel) dashboardHasSidebar() bool {
	if modernSidebar() {
		return classifyTerminal(m.width, m.height) != sizeBelowFloor
	}
	return classifyTerminal(m.width, m.height) == sizeWide
}
func (m *tuiModel) nativeActionRange(server *model.Server) (int, int) {
	width := max(1, m.width-1)
	bodyHeight := max(5, m.height-m.dashboardBodyTop(width)-displayLineCount(m.renderListHelp(len(m.selectedServers()), len(m.bgResults) > 0)))
	return visibleServerRange(len(m.profileActions(server)), m.detailAction, max(1, bodyHeight-3))
}
func nativeMenuLabel() string   { return i18n.T("[Menu]", "[Меню]") }
func nativeSearchLabel() string { return i18n.T("[Search]", "[Поиск]") }
