package cmd

import (
	"github.com/mirivlad/sshkeeper/internal/mux"
	"github.com/mirivlad/sshkeeper/internal/native"
	"os"
)

func launchManagedSession(manager *mux.Manager, alias string, debug bool) (string, error) {
	req, err := nativeRequest(alias)
	if err != nil {
		return "", err
	}
	req.Debug = debug
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	id, err := manager.NewID()
	if err != nil {
		return "", err
	}
	_, err = native.Handoff(req, func(socket, _ string) error {
		return manager.Launch(id, req.Target.Alias, req.Target.ID, exe, socket)
	})
	if err != nil {
		_ = manager.Close(id)
		return "", err
	}
	_ = appDB.UpdateLastConnected(alias)
	return id, nil
}
