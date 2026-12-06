package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mirivlad/sshkeeper/internal/i18n"
	"github.com/mirivlad/sshkeeper/internal/model"
	"github.com/mirivlad/sshkeeper/internal/mux"
	"strings"
)

var ManagedFailureLog func(string) (string, error)

type muxDiagnostic struct {
	session       mux.Session
	log           string
	err           error
	scroll, focus int
	parent        screen
}
type muxDiagnosticLoaded struct {
	id, log string
	err     error
}

func (m *tuiModel) openMuxDiagnostic(id string) (tea.Model, tea.Cmd) {
	s, ok := m.managedSessionByID(id)
	if !ok && ManagedSessions != nil {
		if items, err := ManagedSessions(); err == nil {
			m.SetManagedSessions(items)
			s, ok = m.managedSessionByID(id)
		}
	}
	if !ok || !s.Dead {
		m.err = fmt.Errorf("session is no longer available")
		return m, nil
	}
	m.diagnostic = &muxDiagnostic{session: s, parent: m.screen}
	m.screen = screenMuxDiagnostic
	return m, func() tea.Msg {
		if ManagedFailureLog == nil {
			return muxDiagnosticLoaded{id: id, err: fmt.Errorf("diagnostic output unavailable")}
		}
		log, err := ManagedFailureLog(id)
		return muxDiagnosticLoaded{id: id, log: log, err: err}
	}
}
func (m *tuiModel) ShowMuxFailure(s mux.Session, log string, err error) {
	m.diagnostic = &muxDiagnostic{session: s, log: log, err: err, parent: screenList}
	m.screen = screenMuxDiagnostic
}
func (m *tuiModel) diagnosticProfile() *model.Server {
	if m.diagnostic == nil {
		return nil
	}
	s := m.diagnostic.session
	if s.ProfileID > 0 {
		return m.serverByID(s.ProfileID)
	}
	return m.selectedServerByAlias(s.Alias)
}
func (m *tuiModel) diagnosticLabels() []string {
	return []string{i18n.T("[Reconnect]", "[Переподключиться]"), "[SSH -v]", i18n.T("[Delete]", "[Удалить]"), i18n.T("[Back]", "[Назад]")}
}
func (m *tuiModel) diagnosticAction(i int) (tea.Model, tea.Cmd) {
	d := m.diagnostic
	if d == nil {
		return m, nil
	}
	switch i {
	case 0, 1:
		if server := m.diagnosticProfile(); server != nil {
			action := "mux_reconnect"
			if i == 1 {
				action = "mux_reconnect_debug"
			}
			m.result = &TUIResult{Action: action, Server: server, SessionID: d.session.ID}
			return m, tea.Quit
		}
		d.err = fmt.Errorf("%s", i18n.T("Profile was deleted; reconnect unavailable", "Профиль удалён; переподключение недоступно"))
	case 2:
		m.confirmManagedClose(d.session.ID, d.session.Alias)
	case 3:
		m.screen = d.parent
		m.diagnostic = nil
	}
	return m, nil
}
func (m *tuiModel) updateMuxDiagnostic(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	d := m.diagnostic
	if d == nil {
		m.screen = screenList
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		return m.diagnosticAction(3)
	case tea.KeyTab, tea.KeyRight:
		d.focus = (d.focus + 1) % 4
	case tea.KeyShiftTab, tea.KeyLeft:
		d.focus = (d.focus + 3) % 4
	case tea.KeyUp:
		d.scroll = max(0, d.scroll-1)
	case tea.KeyDown:
		d.scroll++
	case tea.KeyPgUp:
		d.scroll = max(0, d.scroll-max(1, m.height-9))
	case tea.KeyPgDown:
		d.scroll += max(1, m.height-9)
	case tea.KeyEnter, tea.KeySpace:
		return m.diagnosticAction(d.focus)
	}
	return m, nil
}
func (m *tuiModel) diagnosticMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.diagnostic == nil {
		return m, nil
	}
	e := tea.MouseEvent(msg)
	if e.Button == tea.MouseButtonWheelUp {
		m.diagnostic.scroll = max(0, m.diagnostic.scroll-3)
	}
	if e.Button == tea.MouseButtonWheelDown {
		m.diagnostic.scroll += 3
	}
	if e.Action == tea.MouseActionPress && e.Button == tea.MouseButtonLeft {
		// The panel starts after the two header rows and optional notice.
		// Only the first inner row is actionable; never treat SSH output
		// that happens to contain a button label as a control.
		row := 3
		if m.diagnostic.err != nil {
			row++
		}
		if e.Y == row {
			if i := navHit(m.diagnosticLabels(), e.X-2); i >= 0 {
				return m.diagnosticAction(i)
			}
		}
	}
	return m, nil
}
func (m *tuiModel) viewMuxDiagnostic() string {
	d := m.diagnostic
	if d == nil {
		return ""
	}
	notification := ""
	if d.err != nil {
		notification = errorStyle.Render(d.err.Error())
	}
	body := func(w, h int) string {
		inner := max(1, w-4)
		var lines []string
		clean := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\t' || r >= 32 && r != 127 {
				return r
			}
			return -1
		}, ansi.Strip(d.log))
		for _, line := range strings.Split(clean, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "Pane is dead (") {
				continue
			}
			lines = append(lines, wrapCells(line, inner)...)
		}
		if len(lines) == 0 {
			lines = []string{i18n.T("No terminal output recorded.", "Вывод терминала отсутствует.")}
		}
		capacity := max(1, h-4)
		d.scroll = min(max(0, d.scroll), max(0, len(lines)-capacity))
		rows := []string{navLine(m.diagnosticLabels(), d.focus, inner), fmt.Sprintf("%s %d–%d / %d", i18n.T("Output", "Вывод"), d.scroll+1, min(len(lines), d.scroll+capacity), len(lines))}
		rows = append(rows, lines[d.scroll:min(len(lines), d.scroll+capacity)]...)
		return renderPaddedPanel(w, h, rows)
	}
	return renderScreenShell(screenShell{breadcrumb: i18n.T("SSH connection error", "Ошибка SSH-соединения") + " · " + d.session.Alias, status: i18n.Tf("Exit code %s", "Код завершения %s", d.session.ExitStatus), notification: notification, width: m.width, height: m.height, body: body, footer: []helpItem{{Key: "←/→ / Tab", Action: i18n.T("actions", "действия")}, {Key: "↑/↓ / PgUp/PgDn", Action: i18n.T("scroll", "прокрутка")}, {Key: "Enter", Action: i18n.T("activate", "выбрать")}, {Key: "Esc", Action: i18n.T("back", "назад")}}})
}
