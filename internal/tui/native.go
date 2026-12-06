package tui

import (
	"errors"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/mirivlad/sshkeeper/internal/i18n"
	"github.com/mirivlad/sshkeeper/internal/model"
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

func (m *tuiModel) dashboardHasSidebar() bool {
	if OpenNativeSession != nil {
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
