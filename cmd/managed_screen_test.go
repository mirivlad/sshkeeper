package cmd

import (
	"os"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/mirivlad/sshkeeper/internal/tui"
)

func TestManagedScreenHandoff(t *testing.T) {
	for _, failed := range []bool{false, true} {
		f, err := os.CreateTemp(t.TempDir(), "output")
		if err != nil {
			t.Fatal(err)
		}
		var result *tui.TUIResult
		screen := &managedScreen{File: f, result: func() *tui.TUIResult { return result }}
		write := func(seq string) {
			t.Helper()
			if n, err := screen.WriteString(seq); err != nil || n != len(seq) {
				t.Fatalf("write %q: %d %v", seq, n, err)
			}
		}
		write(ansi.SetAltScreenSaveCursorMode)
		write(ansi.EraseEntireScreen)
		result = &tui.TUIResult{Action: "mux_attach"}
		write(ansi.EraseEntireLine)
		write(ansi.ResetAltScreenSaveCursorMode)
		write("session")
		if !failed {
			result = nil
			write(ansi.SetAltScreenSaveCursorMode)
			write(ansi.EraseEntireScreen)
			write(ansi.ResetAltScreenSaveCursorMode)
		}
		screen.restore()
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		want := ansi.SetAltScreenSaveCursorMode + ansi.EraseEntireScreen + "session" + ansi.ResetAltScreenSaveCursorMode
		if failed {
			want += ansi.ShowCursor
		}
		if string(got) != want {
			t.Fatalf("failed=%v, got %q want %q", failed, got, want)
		}
	}
}
