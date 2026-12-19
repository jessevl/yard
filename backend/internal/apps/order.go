// @file order.go
// @description Exports the dependency ordering of containers for the power service, which stops apps in reverse dependency order before a restart.
// Used by: internal/power.
package apps

import "yard/internal/docker"

// StartOrder sorts containers of one compose project so each comes after the services it depends on. Reverse it to stop them.
func StartOrder(cs []docker.Container) []docker.Container { return startOrder(cs) }
