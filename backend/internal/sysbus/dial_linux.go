//go:build linux

// @file dial_linux.go
// @description Connects to the host's system bus through the socket mounted into the container.
package sysbus

import (
	"context"
	"fmt"

	"github.com/godbus/dbus/v5"
)

// Connect opens the host's system bus at SocketAddress and authenticates as the container's root, which the host's
// dbus-daemon sees as uid 0 through the socket's peer credentials.
func Connect(ctx context.Context, opts Options) (*System, error) {
	conn, err := dbus.Connect(SocketAddress, dbus.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("connect to the host's system bus: %w", err)
	}
	return newSystem(godbusCaller{conn: conn}, opts, conn.Close), nil
}
