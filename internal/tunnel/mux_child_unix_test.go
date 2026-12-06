//go:build !windows

package tunnel

import (
	"fmt"
	"os"
	"testing"

	"github.com/mirivlad/sshkeeper/internal/config"
	"github.com/mirivlad/sshkeeper/internal/model"
	"github.com/mirivlad/sshkeeper/internal/mux"
	"github.com/mirivlad/sshkeeper/internal/native"
	keeperSSH "github.com/mirivlad/sshkeeper/internal/ssh"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "__mux-session" {
		req, conn, err := native.Receive(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			_ = mux.RecordExit(1)
			os.Exit(1)
		}
		resolve := func(id int64) (*model.Server, error) {
			if p := req.Profiles[id]; p != nil {
				return p, nil
			}
			return nil, fmt.Errorf("missing route profile")
		}
		get := func(alias, kind string) (string, error) {
			if s, ok := req.Secrets[native.SecretKey(alias, kind)]; ok {
				return s, nil
			}
			return "", fmt.Errorf("missing fixture value")
		}
		err = keeperSSH.ConnectNativeResolved(&config.Config{SSH: req.SSH}, req.Target, resolve, get)
		conn.Close()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			_ = mux.RecordExit(1)
			os.Exit(1)
		}
		_ = mux.RecordExit(0)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
