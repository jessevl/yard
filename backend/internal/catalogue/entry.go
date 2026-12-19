// @file entry.go
// @description What an entry of the pre-built apps catalogue is: a Go value shipped inside Yard, never a remote file, with the Recipe that sets the app up, connects it and resets its password. The list is fixed: there is no remote index and no way to add an entry.
// Used by: suite.go, catalogue.go, api.go.
package catalogue

import (
	"context"
	"errors"
)

// Sections of the pre-built apps page.
const (
	SectionYard  = "yard"
	SectionMedia = "media"
)

// ErrNotSupported is what a recipe answers for something its app does not do.
var ErrNotSupported = errors.New("this app does not do that")

// Secret is a value that prints as dots: a password inside an Instance never reaches a log or an error by accident.
type Secret string

// String implements fmt.Stringer.
func (Secret) String() string { return "••••••••" }

// GoString implements fmt.GoStringer.
func (Secret) GoString() string { return `"••••••••"` }

// Instance is an installed entry as a recipe sees it: its slug under Apps, and who asked (for the audit record).
// User and Password are the person's sign-in, set only while a setup or a reset runs and empty otherwise.
type Instance struct {
	Slug     string
	Actor    string
	IP       string
	User     string
	Password Secret
}

// Recipe is everything Yard does to one app beyond running its compose file. One implementation per app.
type Recipe interface {
	// Prepare writes the first config files and variables before the first start.
	Prepare(ctx context.Context, inst Instance) error
	// Configure runs after the health check: settings through the app's own API.
	Configure(ctx context.Context, inst Instance) error
	// ResetPassword sets a new password for user (empty: the app's admin).
	ResetPassword(ctx context.Context, inst Instance, user, password string) error
}

// Entry is one app Yard offers.
type Entry struct {
	ID, Name, Summary string
	// Section is SectionYard or SectionMedia.
	Section string
	// Image is the repository without a tag; Floor is the minimum release (versions.json).
	Image string
	Floor string
	// Compose is the embedded compose file.
	Compose []byte
	WebPort int
	// Files are the container paths the compose file labels as files (yard.files).
	Files  []string
	Recipe Recipe
	// InstallPath is the endpoint that installs it.
	InstallPath string
}
