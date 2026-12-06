//go:build windows

package native

import "io"

func Open(Request) (*Session, error)             { return nil, ErrUnavailable }
func Receive(string) (Request, io.Closer, error) { return Request{}, nil, ErrUnavailable }

func Handoff(request Request, launch func(socket, alias string) error) (*Session, error) {
	return nil, ErrUnavailable
}
