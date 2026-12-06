package tui

import (
	"fmt"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/mirivlad/sshkeeper/internal/i18n"
	"github.com/mirivlad/sshkeeper/internal/mux"
	sessionpkg "github.com/mirivlad/sshkeeper/internal/session"
)

type sessionScreenModel struct {
	list     list.Model
	sessions []sessionpkg.Window
	width    int
	height   int
	err      error
}

type sessionItem struct {
	window sessionpkg.Window
}

func (i sessionItem) Title() string {
	active := ""
	if i.window.Dead {
		active = i18n.T(" failed", " ошибка")
	} else if i.window.Active {
		active = i18n.T(" active", " активна")
	}
	return fmt.Sprintf("%-28s  #%d%s", truncate(i.window.ServerAlias, 28), i.window.Index, active)
}
func (i sessionItem) Description() string {
	if i.window.Managed {
		if i.window.Dead {
			return i18n.Tf("Connection ended (%s); Enter shows output", "Соединение завершилось (%s); Enter — вывод", i.window.ExitStatus)
		}
		mark := "[ ]"
		if i.window.Keep {
			mark = "[x]"
		}
		return mark + " " + i18n.T("Keep on exit (Space)", "Сохранять при выходе (Пробел)")
	}
	if i.window.StartedAt.IsZero() {
		return i18n.T("tmux window ", "окно tmux ") + i.window.ID
	}
	return i18n.Tf("running %s · tmux %s", "работает %s · tmux %s", time.Since(i.window.StartedAt).Round(time.Second), i.window.ID)
}

func (i sessionItem) FilterValue() string {
	return i.window.ServerAlias + " " + i.window.Name
}

func newSessionScreenModel(w, h int) *sessionScreenModel {
	l := list.New([]list.Item{}, list.NewDefaultDelegate(), w, managerListHeight(h))
	l.Title = i18n.T("Sessions", "Сессии")
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)
	l.SetShowHelp(false)
	l.Styles.Title = titleStyle
	return &sessionScreenModel{list: l, width: w, height: h}
}

func (m *sessionScreenModel) loadSessions() tea.Cmd {
	return func() tea.Msg {
		windows, err := listAllSessions()
		return sessionsLoadedMsg{sessions: windows, err: err, closed: true}
	}
}
func listAllSessions() ([]sessionpkg.Window, error) {
	if ManagedSessions == nil {
		return sessionpkg.List()
	}
	items, err := ManagedSessions()
	if err != nil {
		return nil, err
	}
	var windows []sessionpkg.Window
	for i, s := range items {
		windows = append(windows, sessionpkg.Window{ID: s.ID, Index: sessionTabNumber(s, i), ServerAlias: s.Alias, StartedAt: s.StartedAt, Managed: true, Keep: s.Keep, Dead: s.Dead, ExitStatus: s.ExitStatus})
	}
	// Existing optional legacy tmux sessions remain accessible, without changing their lifetime.
	if old, err := sessionpkg.List(); err == nil {
		windows = append(windows, old...)
	}
	return windows, nil
}
func (m *sessionScreenModel) setSessions(windows []sessionpkg.Window) {
	m.sessions = windows
	items := make([]list.Item, len(windows))
	for index, window := range windows {
		items[index] = sessionItem{window: window}
	}
	m.list.SetItems(items)
}

func (m *sessionScreenModel) selected() *sessionpkg.Window {
	item, ok := m.list.SelectedItem().(sessionItem)
	if !ok {
		return nil
	}
	window := item.window
	return &window
}

func (m *sessionScreenModel) closeSelected() tea.Cmd {
	selected := m.selected()
	if selected == nil {
		return nil
	}
	id := selected.ID
	return func() tea.Msg {
		err := sessionpkg.Close(id)
		windows, listErr := listAllSessions()
		if err == nil {
			err = listErr
		}
		return sessionsLoadedMsg{sessions: windows, err: err, closed: true}
	}
}
func (m *sessionScreenModel) View() string {
	notification := ""
	if m.err != nil {
		notification = errorStyle.Render(i18n.Tf("Error: %v", "Ошибка: %v", m.err))
	}
	body := func(width, height int) string {
		if len(m.sessions) == 0 {
			return renderPaddedPanel(width, height, []string{dashboardHelp(i18n.T("No active SSH sessions.", "Нет активных SSH-сессий."))})
		}
		capacity := max(1, height-2)
		start, end := visibleServerRange(len(m.sessions), m.list.Index(), max(1, capacity/2))
		lines := make([]string, 0, capacity)
		for index := start; index < end; index++ {
			item := sessionItem{window: m.sessions[index]}
			marker := "  "
			if index == m.list.Index() {
				marker = "> "
			}
			lines = append(lines, marker+item.Title(), "    "+item.Description())
		}
		return renderPaddedPanel(width, height, lines)
	}
	active, failed := 0, 0
	for _, s := range m.sessions {
		if s.Dead {
			failed++
		} else {
			active++
		}
	}
	return renderScreenShell(screenShell{
		breadcrumb:   i18n.T("Sessions", "Сессии"),
		status:       i18n.Tf("%d active · %d failed", "Активных: %d · ошибок: %d", active, failed),
		notification: notification,
		width:        m.width,
		height:       m.height,
		body:         body,
		footer: []helpItem{
			{Key: "Enter", Action: i18n.T("attach", "подключиться")},
			{Key: "Ctrl+D (d)", Action: i18n.T("close", "закрыть")},
			{Key: "Space", Action: i18n.T("keep on exit", "сохранять при выходе")},
			{Key: "Ctrl+R (r)", Action: i18n.T("refresh", "обновить")},
			{Key: "Ctrl+H", Action: i18n.T("help", "справка")},
			{Key: "Esc", Action: i18n.T("back", "назад")},
		},
	})
}

type sessionsLoadedMsg struct {
	sessions []sessionpkg.Window
	err      error
	closed   bool
}

func sessionTabNumber(s mux.Session, i int) int {
	if s.Tab > 0 {
		return s.Tab
	}
	return i + 1
}
