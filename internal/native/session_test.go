package native

import (
	"reflect"
	"testing"
)

func TestLaunchSpecsUseNativeTabs(t *testing.T) {
	executable := "/tmp/path with spaces/sshkeeper"
	socket := "/tmp/one-use/s"
	for _, kind := range []string{"gnome-terminal", "konsole", "kitty", "xterm", "zutty", "alacritty", "x-terminal-emulator"} {
		spec, err := launchSpec(kind, executable, socket, "server")
		if err != nil {
			t.Fatal(err)
		}
		if got := spec.Args[len(spec.Args)-3:]; !reflect.DeepEqual(got, []string{executable, "__native-session", socket}) {
			t.Fatalf("%s argv: %q", kind, got)
		}
	}
	spec, err := launchSpec("xfce4-terminal", executable, socket, "server")
	if err != nil {
		t.Fatal(err)
	}
	if spec.Args[0] != "--tab" {
		t.Fatal("XFCE does not request native tab")
	}
}
func TestExplicitCurrentTerminalDisablesLauncher(t *testing.T) {
	t.Setenv("SSHKEEPER_TERMINAL", "current")
	if Available() {
		t.Fatal("current terminal mode tried GUI launcher")
	}
}
