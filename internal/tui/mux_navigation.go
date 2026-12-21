package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/mirivlad/sshkeeper/internal/i18n"
	"github.com/mirivlad/sshkeeper/internal/mux"
	"strings"
)

func (m *tuiModel) liveManaged() []mux.Session {
	var live []mux.Session
	for _, s := range m.runtime.managed {
		if !s.Dead {
			live = append(live, s)
		}
	}
	return live
}
func (m *tuiModel) tabLabels() []string {
	labels := []string{"[0 " + i18n.T("Servers", "Серверы") + "]"}
	for i, s := range m.liveManaged() {
		labels = append(labels, fmt.Sprintf("[%d %s]", sessionTabNumber(s, i), truncateCells(s.Alias, 24)))
	}
	return labels
}
func (m *tuiModel) headerLabels() []string {
	labels := []string{nativeMenuLabel(), nativeSearchLabel()}
	if managedMode() {
		labels = append(labels, fmt.Sprintf("%s (%d)", managedSessionsLabel(), len(m.liveManaged())))
	}
	return labels
}
func navLine(labels []string, selected, width int) string {
	var parts []string
	for i, label := range labels {
		if i == selected {
			parts = append(parts, selectedRowStyle.Render(label))
		} else {
			parts = append(parts, brandStyle.Render(label))
		}
	}
	return fitLine(strings.Join(parts, "  "), width)
}

// Keep the keyboard focused tab visible even if the terminal is narrow.
func (m *tuiModel) visibleTabs(width int) ([]string, int) {
	labels := m.tabLabels()
	start := 0
	m.dashboardTab = min(max(0, m.dashboardTab), len(labels)-1)
	if m.dashboardFocus == 2 {
		for start < m.dashboardTab && lineWidth(strings.Join(labels[start:m.dashboardTab+1], "  ")) > width {
			start++
		}
	}
	end := start
	for end < len(labels) && (end == start || lineWidth(strings.Join(labels[start:end+1], "  ")) <= width) {
		end++
	}
	return labels[start:end], start
}
func (m *tuiModel) renderManagedTabs(width int) string {
	labels, start := m.visibleTabs(width)
	selected := 0 - start
	if m.dashboardFocus == 2 {
		selected = m.dashboardTab - start
	}
	return navLine(labels, selected, width)
}
func (m *tuiModel) renderHeaderControls(width int) string {
	selected := -1
	if m.dashboardFocus == 3 {
		selected = m.dashboardHeader
	}
	return navLine(m.headerLabels(), selected, width)
}

// The dashboard is slot zero. Session numbers can have gaps after a close.
func (m *tuiModel) managedShortcut(msg tea.KeyMsg) tea.Cmd {
	if msg.Paste || msg.Alt {
		return nil
	}
	switch strings.ToLower(msg.String()) {
	case "left":
		return m.activateTab(len(m.liveManaged()))
	case "right":
		return m.activateTab(1)
	case " ", "m":
		return m.activateHeader(0)
	case "n":
		if item, ok := m.selectedServerItem(); ok {
			return func() tea.Msg { return connectRequestMsg{server: item.server} }
		}
	case "g":
		m.managerParent = screenList
		m.screen = screenTags
		return m.loadTagsCmd()
	case "0":
		return m.activateTab(0)
	default:
		if len(msg.Runes) == 1 && msg.Runes[0] >= '1' && msg.Runes[0] <= '9' {
			for i, session := range m.liveManaged() {
				if sessionTabNumber(session, i) == int(msg.Runes[0]-'0') {
					return m.activateTab(i + 1)
				}
			}
		}
	}
	return nil
}

func (m *tuiModel) activateTab(i int) tea.Cmd {
	m.dashboardFocus = 0
	if i == 0 {
		return nil
	}
	live := m.liveManaged()
	if i > 0 && i <= len(live) {
		m.result = &TUIResult{Action: "mux_attach", SessionID: live[i-1].ID}
		return tea.Quit
	}
	return nil
}
func (m *tuiModel) activateHeader(i int) tea.Cmd {
	m.dashboardFocus = 0
	switch i {
	case 0:
		m.openManageMenu("add")
	case 1:
		_, cmd := m.startFilter()
		return cmd
	case 2:
		if managedMode() {
			m.managerParent = screenList
			m.sessionScreen = newSessionScreenModel(m.width, m.height)
			m.screen = screenSessionManager
			return m.sessionScreen.loadSessions()
		}
	}
	return nil
}
func (m *tuiModel) dashboardNavigation(msg tea.KeyMsg) (bool, tea.Cmd) {
	if msg.Type == tea.KeyTab || msg.Type == tea.KeyShiftTab {
		order := []int{0}
		if m.dashboardHasSidebar() && m.selectedServer() != nil {
			order = append(order, 1)
		}
		if managedMode() {
			order = append(order, 2)
		}
		order = append(order, 3)
		i := 0
		for n, v := range order {
			if v == m.dashboardFocus {
				i = n
				break
			}
		}
		if msg.Type == tea.KeyTab {
			i = (i + 1) % len(order)
		} else {
			i = (i + len(order) - 1) % len(order)
		}
		m.dashboardFocus = order[i]
		return true, nil
	}
	if msg.Type == tea.KeyEsc && m.dashboardFocus != 0 {
		m.dashboardFocus = 0
		return true, nil
	}
	// Existing direct shortcuts work from every dashboard focus.
	if msg.Type == tea.KeyCtrlF || msg.Type == tea.KeyCtrlS || (msg.Type == tea.KeyRunes && msg.String() == "/") {
		return true, m.activateHeader(1)
	}
	if msg.Type == tea.KeyRunes && (msg.String() == "m" || msg.String() == "M") {
		return true, m.activateHeader(0)
	}
	if m.dashboardFocus != 2 && m.dashboardFocus != 3 {
		return false, nil
	}
	index := &m.dashboardTab
	count := len(m.tabLabels())
	if m.dashboardFocus == 3 {
		index = &m.dashboardHeader
		count = len(m.headerLabels())
	}
	*index = min(max(0, *index), count-1)
	switch msg.Type {
	case tea.KeyLeft, tea.KeyUp:
		*index = (*index + count - 1) % count
	case tea.KeyRight, tea.KeyDown:
		*index = (*index + 1) % count
	case tea.KeyEnter, tea.KeySpace:
		if m.dashboardFocus == 2 {
			return true, m.activateTab(*index)
		}
		return true, m.activateHeader(*index)
	}
	return true, nil
}
func navHit(labels []string, x int) int {
	pos := 0
	for i, label := range labels {
		end := pos + lineWidth(label)
		if x >= pos && x < end {
			return i
		}
		pos = end + 2
	}
	return -1
}
func (m *tuiModel) dashboardHeaderMouse(x, y int) (bool, tea.Cmd) {
	if managedMode() && y == 0 {
		labels, start := m.visibleTabs(max(1, m.width-1))
		if i := navHit(labels, x); i >= 0 {
			return true, m.activateTab(i + start)
		}
		return true, nil
	}
	row := 2
	if managedMode() {
		row++
	}
	if y == row {
		if i := navHit(m.headerLabels(), x); i >= 0 {
			return true, m.activateHeader(i)
		}
		return true, nil
	}
	return false, nil
}
