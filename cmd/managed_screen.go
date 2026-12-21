package cmd

import (
	"os"

	"github.com/charmbracelet/x/ansi"
	"github.com/mirivlad/sshkeeper/internal/tui"
)

func managedAction(result *tui.TUIResult) bool {
	if result == nil {
		return false
	}
	switch result.Action {
	case "mux_open", "mux_attach", "mux_reconnect", "mux_reconnect_debug":
		return true
	}
	return false
}

// Bubble Tea writes mode changes via WriteString and paints frames via Write.
// Retain the alternate screen across managed SSH handoffs only. Both renderers
// repaint whole rows on entry, so the shell and a blank frame need never show.
type managedScreen struct {
	*os.File
	result   func() *tui.TUIResult
	held     bool
	resuming bool
}

func (s *managedScreen) WriteString(seq string) (int, error) {
	switch seq {
	case ansi.EraseEntireLine, ansi.ResetAltScreenSaveCursorMode:
		if managedAction(s.result()) {
			s.held = true
			return len(seq), nil
		}
	case ansi.SetAltScreenSaveCursorMode:
		if s.held {
			s.held = false
			s.resuming = true
			return len(seq), nil
		}
	case ansi.EraseEntireScreen:
		if s.resuming {
			s.resuming = false
			return len(seq), nil
		}
	}
	return s.File.WriteString(seq)
}

// A refresh can fail before the dashboard takes the terminal back.
func (s *managedScreen) restore() {
	if s.held {
		_, _ = s.File.WriteString(ansi.ResetAltScreenSaveCursorMode + ansi.ShowCursor)
	}
}
