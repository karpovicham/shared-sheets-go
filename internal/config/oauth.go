package config

import (
	"errors"
	"net"
	"net/url"
	"strconv"

	api "google.golang.org/api/sheets/v4"
)

const DefaultOrigin = "http://127.0.0.1:48237"

// OAuth combines a browser origin with a strictly local bind address.
// Never resolve a configurable hostname to choose the listener interface.
type OAuth struct {
	Origin  string
	Address string
	Scope   string
}

func parseOAuth(origin, scope string) (OAuth, error) {
	if scope == "drive.file" {
		scope = api.DriveFileScope
	}
	if scope != api.DriveFileScope {
		return OAuth{}, errors.New("auth.scope must be drive.file or its full Google scope URL")
	}
	invalid := errors.New("auth.origin must be an HTTP loopback origin with an explicit port, e.g. " + DefaultOrigin)
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || origin != "http://"+u.Host {
		return OAuth{}, invalid
	}
	host := u.Hostname()
	switch host {
	case "localhost":
		host = "127.0.0.1"
	case "127.0.0.1", "::1":
	default:
		return OAuth{}, invalid
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 || port == 80 || strconv.FormatUint(port, 10) != u.Port() {
		return OAuth{}, invalid
	}
	return OAuth{Origin: origin, Address: net.JoinHostPort(host, u.Port()), Scope: scope}, nil
}
