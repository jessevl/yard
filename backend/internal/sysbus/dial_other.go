//go:build !linux

// @file dial_other.go
// @description Yard only manages Linux hosts; elsewhere (development on Windows or macOS) use the Fake.
package sysbus

import (
	"context"
	"errors"
)

// Connect fails off Linux: there is no host system bus to manage.
func Connect(context.Context, Options) (*System, error) {
	return nil, errors.New("sysbus: the host's system bus exists only on Linux; use the fake host")
}
