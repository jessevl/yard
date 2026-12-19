// @file hostshell.go
// @description Tells the host shell whether an admin's Linux user exists on the server, from /etc/passwd through hostfs.
// Used by: Setup in server.go.
package server

import (
	"strings"

	"yard/internal/hostfs"
)

// hostUserExists reads /etc/passwd for every ticket. When the file cannot be read it says yes: the shell then fails on its own
// with the host's message, which is better than refusing everyone because of a read error.
func hostUserExists(fs *hostfs.FS) func(string) bool {
	if fs == nil {
		return nil
	}
	return func(name string) bool {
		data, err := fs.ReadFile("/etc/passwd")
		if err != nil {
			return true
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, name+":") {
				return true
			}
		}
		return false
	}
}
