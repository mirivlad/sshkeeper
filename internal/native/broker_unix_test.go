//go:build !windows

package native

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mirivlad/sshkeeper/internal/model"
)

func TestNativeHandoffOneUseAndLifetime(t *testing.T) {
	received := make(chan Request, 1)
	childExit := make(chan struct{})
	childErr := make(chan error, 1)
	req := Request{Target: &model.Server{Alias: "test-server"}, Profiles: map[int64]*model.Server{22: {ID: 22, Alias: "jump"}}, Secrets: map[string]string{SecretKey("jump", "key_passphrase"): "synthetic-value"}}
	session, err := openWithLauncher(req, func(socket, alias string) error {
		dir, err := os.Stat(filepath.Dir(socket))
		if err != nil {
			return err
		}
		info, err := os.Stat(socket)
		if err != nil {
			return err
		}
		if dir.Mode().Perm() != 0700 || info.Mode().Perm() != 0600 {
			return fmt.Errorf("insecure socket permissions")
		}
		go func() {
			r, conn, err := Receive(socket)
			if err != nil {
				childErr <- err
				return
			}
			received <- r
			<-childExit
			childErr <- conn.Close()
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		select {
		case childExit <- struct{}{}:
		default:
		}
	}()
	if session.Alias != "test-server" {
		t.Fatal(session.Alias)
	}
	if _, err = os.Stat(filepath.Join("/tmp", session.ID)); !os.IsNotExist(err) {
		t.Fatal("one-shot socket not removed")
	}
	select {
	case r := <-received:
		if r.Target.Alias != "test-server" || r.Profiles[22].Alias != "jump" || r.Secrets[SecretKey("jump", "key_passphrase")] != "synthetic-value" {
			t.Fatal("handoff lost profile data")
		}
	case err := <-childErr:
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("child did not receive payload")
	}
	select {
	case <-session.Done:
		t.Fatal("session ended before terminal child exited")
	default:
	}
	// End the child and check the manager observes EOF.
	childExit <- struct{}{}
	select {
	case <-session.Done:
	case <-time.After(time.Second):
		t.Fatal("exit not detected")
	}
}
