//go:build !windows

package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mirivlad/sshkeeper/internal/model"
	"golang.org/x/term"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "__native-session" {
		req, conn, err := Receive(os.Args[2])
		if err != nil {
			os.Exit(2)
		}
		if req.Target.Alias != "graphical-fixture" || !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
			os.Exit(3)
		}
		if err = os.WriteFile(os.Getenv("SK_NATIVE_GRAPHICAL_MARKER"), []byte("native tty"), 0600); err != nil {
			os.Exit(4)
		}
		conn.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestNativeRealGraphicalTerminal(t *testing.T) {
	if os.Getenv("SK_NATIVE_GRAPHICAL_TEST") != "1" {
		t.Skip("opt-in graphical terminal test")
	}
	if _, err := exec.LookPath("zutty"); err != nil {
		t.Skip("zutty unavailable")
	}
	t.Setenv("SSHKEEPER_TERMINAL", "zutty")
	marker := filepath.Join(t.TempDir(), "ready")
	t.Setenv("SK_NATIVE_GRAPHICAL_MARKER", marker)
	session, err := Open(Request{Target: &model.Server{Alias: "graphical-fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-session.Done:
	case <-time.After(5 * time.Second):
		t.Fatal("terminal child did not exit")
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "native tty" {
		t.Fatalf("child did not receive a genuine terminal: %v", err)
	}
}
