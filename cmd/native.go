package cmd

import (
	"fmt"
	"os"

	"github.com/mirivlad/sshkeeper/internal/config"
	"github.com/mirivlad/sshkeeper/internal/model"
	"github.com/mirivlad/sshkeeper/internal/native"
	"github.com/mirivlad/sshkeeper/internal/ssh"
)

func nativeRequest(alias string) (native.Request, error) {
	server, err := appDB.GetServer(alias)
	if err != nil {
		return native.Request{}, err
	}
	plan, err := ssh.PlanConnection(server, dbProfileResolver)
	if err != nil {
		return native.Request{}, err
	}
	request := native.Request{SSH: cfg.SSH, Target: server, Profiles: map[int64]*model.Server{}, Secrets: map[string]string{}}
	get := serverVaultFunc(server)
	save := func(profile *model.Server) error {
		kind := ""
		switch profile.AuthMethod {
		case model.AuthPassword:
			kind = "ssh_password"
		case model.AuthKeyPassphrase:
			kind = "key_passphrase"
		}
		if kind != "" {
			value, err := get(profile.Alias, kind)
			if err != nil {
				return err
			}
			request.Secrets[native.SecretKey(profile.Alias, kind)] = value
		}
		return nil
	}
	if err = save(server); err != nil {
		return native.Request{}, err
	}
	for _, hop := range plan.Hops {
		if hop.Server != nil {
			request.Profiles[hop.Server.ID] = hop.Server
			if err = save(hop.Server); err != nil {
				return native.Request{}, err
			}
		}
	}
	return request, nil
}

func openNativeSession(alias string) (*native.Session, error) {
	request, err := nativeRequest(alias)
	if err != nil {
		return nil, err
	}
	session, err := native.Open(request)
	if err == nil {
		_ = appDB.UpdateLastConnected(alias)
	}
	return session, err
}

// This child is deliberately handled before Cobra's DB/vault initialization.
// It receives a narrowly scoped snapshot, not the master password or vault.
func runNativeChild(socket string, hold bool) error {
	request, conn, err := native.Receive(socket)
	if err != nil {
		return err
	}
	defer conn.Close()
	resolve := func(id int64) (*model.Server, error) {
		if p := request.Profiles[id]; p != nil {
			return p, nil
		}
		return nil, fmt.Errorf("route profile %d missing", id)
	}
	secret := func(alias, kind string) (string, error) {
		if v, ok := request.Secrets[native.SecretKey(alias, kind)]; ok {
			return v, nil
		}
		return "", fmt.Errorf("secret missing for %s", alias)
	}
	err = ssh.ConnectNativeDebugResolved(&config.Config{SSH: request.SSH}, request.Target, resolve, secret, request.Debug)
	if err != nil && hold {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprint(os.Stderr, "Press Enter to close / Нажмите Enter для закрытия: ")
		var b [1]byte
		_, _ = os.Stdin.Read(b[:])
	}
	return err
}
