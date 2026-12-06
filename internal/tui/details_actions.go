package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mirivlad/sshkeeper/internal/i18n"
	"github.com/mirivlad/sshkeeper/internal/model"
)

type profileAction struct {
	sessionID string
	id        string
	label     string
	hint      string
}

func (m *tuiModel) profileActions(server *model.Server) []profileAction {
	if server == nil {
		return nil
	}
	actions := []profileAction{{
		id:    "connect",
		label: i18n.T("Connect", "Подключиться"),
		hint:  i18n.T("open SSH workspace tab", "открыть SSH-вкладку"),
	}}
	forwards := m.forwardIndex[server.ID]
	enabled := enabledForwardCount(forwards)
	running := m.runtime.tunnels[server.Alias] > 0
	if enabled > 0 || running {
		actions = append(actions, profileAction{
			id:    "tunnel-connect",
			label: i18n.T("Tunnel + Connect", "Туннель + подключение"),
			hint:  i18n.T("keep tunnel in background and open SSH tab", "оставить туннель в фоне и открыть SSH-вкладку"),
		})
		toggle := profileAction{
			id:    "tunnel-start",
			label: i18n.T("Start background tunnel", "Запустить фоновый туннель"),
			hint:  i18n.T("run enabled forwards without leaving sshkeeper", "запустить включённые пробросы, не покидая sshkeeper"),
		}
		if running {
			toggle.id = "tunnel-stop"
			toggle.label = i18n.T("Stop background tunnel", "Остановить фоновый туннель")
			toggle.hint = i18n.T("SSH workspace tabs stay open", "SSH-вкладки останутся открыты")
		}
		actions = append(actions, toggle)
	}
	actions = append(actions, profileAction{
		id:    "forwards",
		label: i18n.T("Port-forward rules", "Правила проброса"),
		hint:  i18n.T("add, edit, enable or disable forwards", "добавить, изменить, включить или выключить пробросы"),
	})
	if modernSidebar() {
		actions[0].hint = i18n.T("open in system terminal", "открыть в системном терминале")
		if managedMode() {
			actions[0].label = i18n.T("New SSH session", "Новая SSH-сессия")
			actions[0].hint = ""
			var rows []profileAction
			for i, s := range m.managedFor(server) {
				n := sessionTabNumber(s, i)
				label := i18n.Tf("Session %d: open", "Сессия %d: открыть", n)
				if s.Dead {
					label = i18n.Tf("Session %d: error (%s)", "Сессия %d: ошибка (%s)", n, s.ExitStatus)
				}
				actionID := "mux_attach"
				if s.Dead {
					actionID = "mux_log"
				}
				rows = append(rows, profileAction{id: actionID, sessionID: s.ID, label: label})
				if !s.Dead {
					mark := "[ ]"
					if s.Keep {
						mark = "[x]"
					}
					rows = append(rows, profileAction{id: "mux_keep", sessionID: s.ID, label: fmt.Sprintf("%s %s", mark, i18n.Tf("Keep session %d", "Сохранять сессию %d", n))})
				} else {
					rows = append(rows, profileAction{id: "mux_reconnect", sessionID: s.ID, label: i18n.Tf("Reconnect %d", "Переподключить %d", n)})
				}
				rows = append(rows, profileAction{id: "mux_close", sessionID: s.ID, label: i18n.Tf("Close session %d", "Закрыть сессию %d", n)})
			}
			actions = append(append(append([]profileAction{}, actions[0]), rows...), actions[1:]...)
		}
		if enabled > 0 {
			actions = append(actions, profileAction{id: "tunnel", label: i18n.T("Connect with forwards", "Подключить с пробросом")}, profileAction{id: "tunnel_n", label: i18n.T("Foreground tunnel only", "Туннель без оболочки")})
		}
		actions = append(actions,
			profileAction{id: "test", label: i18n.T("Test connection", "Проверить соединение")},
			profileAction{id: "edit", label: i18n.T("Edit profile", "Изменить профиль")},
			profileAction{id: "route", label: i18n.T("SSH route", "SSH-маршрут")},
			profileAction{id: "template", label: i18n.T("Run command template", "Выполнить шаблон")},
		)
		if m.sessionsAvailable && !managedMode() {
			actions = append(actions, profileAction{id: "session_open", label: i18n.T("Persistent tmux", "Постоянная tmux-сессия")})
		}
		actions = append(actions,
			profileAction{id: "more", label: i18n.T("Tunnel / other actions…", "Туннели / другие действия…")},
			profileAction{id: "delete", label: i18n.T("Delete profile", "Удалить профиль")},
		)
	}
	return actions
}

// detailActionIndexAtLine maps an inner right-panel row to a profile action.
// It derives the hit row from the same rendered detail lines used by the
// dashboard so mouse hit-testing follows layout changes automatically.
func (m *tuiModel) detailActionIndexAtLine(server *model.Server, width, line int) int {
	if server == nil || line < 0 {
		return -1
	}
	actions := m.profileActions(server)
	if modernSidebar() {
		start, end := m.nativeActionRange(server)
		// First inner row is the Actions heading; then the scrollable actions.
		index := start + line - 1
		if line >= 1 && index < end {
			return index
		}
		return -1
	}
	if len(actions) == 0 {
		return -1
	}
	lines := m.serverDetailLines(server, width)
	if line >= len(lines) {
		return -1
	}
	text := lines[line]
	for index, action := range actions {
		if strings.Contains(text, action.label) {
			return index
		}
	}
	return -1
}

func (m *tuiModel) clampDetailAction(server *model.Server) {
	actions := m.profileActions(server)
	if len(actions) == 0 {
		m.detailAction = 0
		return
	}
	if m.detailAction < 0 {
		m.detailAction = len(actions) - 1
	}
	if m.detailAction >= len(actions) {
		m.detailAction = 0
	}
}

func (m *tuiModel) detailActionLines(server *model.Server, width int) []string {
	actions := m.profileActions(server)
	if len(actions) == 0 {
		return nil
	}
	m.clampDetailAction(server)
	lines := []string{"", dashboardSection(i18n.T("Actions", "Действия"))}
	start, end := 0, len(actions)
	if modernSidebar() {
		start, end = m.nativeActionRange(server)
		heading := i18n.T("Actions", "Действия")
		if end-start < len(actions) {
			heading += fmt.Sprintf(" %d–%d/%d", start+1, end, len(actions))
		}
		lines = []string{dashboardSection(heading)}
	}
	for index := start; index < end; index++ {
		action := actions[index]
		marker := "  "
		label := normalStyle.Render(action.label)
		if m.dashboardFocus == 1 && index == m.detailAction {
			marker = cursorStyle.Render(glyphs.cursor) + " "
			label = selectedRowStyle.Render(action.label)
		}
		line := marker + label
		if width >= 46 && action.hint != "" {
			line += mutedStyle.Render("  " + action.hint)
		}
		lines = append(lines, fitLine(line, max(1, width)))
	}
	return lines
}

func (m *tuiModel) updateDetailActions(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	server := m.selectedServer()
	if server == nil {
		m.dashboardFocus = 0
		m.detailAction = 0
		return m, nil
	}
	m.clampDetailAction(server)
	actions := m.profileActions(server)
	switch msg.Type {
	case tea.KeyEsc, tea.KeyTab, tea.KeyShiftTab:
		m.dashboardFocus = 0
		return m, nil
	case tea.KeyUp:
		m.detailAction--
		m.clampDetailAction(server)
		return m, nil
	case tea.KeyDown:
		m.detailAction++
		m.clampDetailAction(server)
		return m, nil
	case tea.KeySpace:
		if modernSidebar() && len(actions) > 0 && actions[m.detailAction].id == "mux_keep" {
			return m.runDetailAction(server, actions[m.detailAction])
		}
		return m, nil
	case tea.KeyEnter:
		if len(actions) == 0 {
			return m, nil
		}
		return m.runDetailAction(server, actions[m.detailAction])
	case tea.KeyRunes:
		switch msg.String() {
		case "k", "K":
			m.detailAction--
			m.clampDetailAction(server)
			return m, nil
		case "j", "J":
			m.detailAction++
			m.clampDetailAction(server)
			return m, nil
		}
	}
	return m, nil
}

func (m *tuiModel) runDetailAction(server *model.Server, action profileAction) (tea.Model, tea.Cmd) {
	if modernSidebar() && action.id != "tunnel-start" && action.id != "tunnel-stop" && action.id != "tunnel-connect" && action.id != "mux_keep" {
		m.dashboardFocus = 0
	}
	switch action.id {
	case "mux_log":
		return m.openMuxDiagnostic(action.sessionID)
	case "mux_attach":
		if s, ok := m.managedSessionByID(action.sessionID); ok && s.Dead {
			return m.openMuxDiagnostic(s.ID)
		}
		m.result = &TUIResult{Action: "mux_attach", SessionID: action.sessionID, Server: server}
		return m, tea.Quit
	case "mux_reconnect":
		m.result = &TUIResult{Action: "mux_reconnect", SessionID: action.sessionID, Server: server}
		return m, tea.Quit
	case "mux_keep":
		if s, ok := m.managedSessionByID(action.sessionID); ok && !s.Dead {
			return m, func() tea.Msg { return managedChangedMsg{err: SetManagedKeep(s.ID, !s.Keep)} }
		}
		return m, nil
	case "mux_close":
		m.confirmManagedClose(action.sessionID, server.Alias)
		return m, nil
	case "test":
		return m, m.testServersCmd([]*model.Server{server})
	case "edit", "route":
		m.form = newEditFormModel(server, m.width, m.height)
		m.form.setRouteProfiles(m.servers)
		if action.id == "route" {
			m.form.focusIdx = 7
			m.form.updateFocus()
		}
		m.screen = screenForm
		return m, nil
	case "template":
		return m.openTemplatePicker()
	case "delete":
		m.confirmServerDelete(server)
		return m, nil
	case "tunnel", "tunnel_n":
		m.result = &TUIResult{Server: server, Servers: []*model.Server{server}, Action: action.id}
		return m, tea.Quit
	case "more":
		return m.openServerActions(server, screenList, nil)
	case "session_open":
		m.result = &TUIResult{Server: server, Action: "session_open"}
		return m, tea.Quit
	case "connect":
		return m, func() tea.Msg { return connectRequestMsg{server: server} }
	case "tunnel-connect":
		if m.runtime.tunnels[server.Alias] > 0 {
			return m.openWorkspaceSession(server.Alias)
		}
		m.pendingTunnelConnect = server.Alias
		return m.beginBackgroundTunnel(server, screenList)
	case "tunnel-start":
		return m.beginBackgroundTunnel(server, screenList)
	case "tunnel-stop":
		alias := server.Alias
		if StopBackgroundTunnels == nil {
			return m, func() tea.Msg {
				return backgroundTunnelStoppedMsg{alias: alias, err: fmt.Errorf("%s", i18n.T("tunnel stop is unavailable", "остановка туннеля недоступна"))}
			}
		}
		m.success = i18n.Tf("Stopping tunnel for %s...", "Остановка туннеля для %s...", alias)
		return m, func() tea.Msg {
			return backgroundTunnelStoppedMsg{alias: alias, err: StopBackgroundTunnels(alias)}
		}
	case "forwards":
		m.forwardScreen = newForwardScreenModel(server.ID, server.Alias, m.width, m.height)
		m.screen = screenForwardList
		m.dashboardFocus = 0
		return m, m.forwardScreen.loadForwards()
	}
	return m, nil
}
