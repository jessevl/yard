// @file 001_users.go
// @description Turns PocketBase's users collection into Yard's accounts: the two kinds of account, the Linux name each is kept in sync with, the admin's TOTP second factor, and access rules that leave every change to Yard's own endpoints.
//
// Idempotent: fields and the index are added only if missing. No down migration, as in Drift.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Account roles. Admins sign in to Yard; members sign in for their own apps and account.
const (
	RoleAdmin  = "admin"
	RoleShares = "shares"
)

func init() {
	m.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		for _, f := range []core.Field{
			&core.SelectField{Name: "role", Required: true, MaxSelect: 1, Values: []string{RoleAdmin, RoleShares}},
			// The Linux user name, which is also the name people sign in with and see on shares.
			&core.TextField{Name: "linuxName", Required: true, Min: 1, Max: 32, Pattern: `^[a-z_][a-z0-9_-]*$`},
			// The TOTP seed, sealed with Yard's key (internal/secrets); never sent to clients.
			&core.TextField{Name: "totpSecret", Hidden: true},
			// The last TOTP time step accepted, so a code can't be used twice.
			&core.NumberField{Name: "totpLastStep", Hidden: true, OnlyInt: true},
		} {
			if users.Fields.GetByName(f.GetName()) == nil {
				users.Fields.Add(f)
			}
		}
		users.AddIndex("idx_users_linux_name", true, "linuxName", "")

		// People don't need an e-mail address; they sign in with their Linux name.
		if email, ok := users.Fields.GetByName("email").(*core.EmailField); ok {
			email.Required = false
		}
		// A stronger bcrypt cost than PocketBase's default 10: these passwords can reach root. internal/auth's timing
		// equaliser uses the same cost.
		if pw, ok := users.Fields.GetByName("password").(*core.PasswordField); ok {
			pw.Cost = 12
			if pw.Min < 10 {
				pw.Min = 10
			}
		}

		// Yard's own login endpoint checks password and TOTP together (internal/auth). PocketBase's built-in sign-in
		// methods stay off, so none of them can skip the second factor.
		users.PasswordAuth.Enabled = false
		users.OTP.Enabled = false
		users.MFA.Enabled = false
		users.OAuth2.Enabled = false

		// Only admins can hold a token. PocketBase checks this rule whenever it issues one.
		users.AuthRule = types.Pointer("role = '" + RoleAdmin + "'")
		// People are created, changed and removed through Yard's endpoints only, which keep Linux and Samba in sync.
		// The record API may only read oneself.
		users.ListRule = types.Pointer("id = @request.auth.id")
		users.ViewRule = types.Pointer("id = @request.auth.id")
		users.CreateRule = nil
		users.UpdateRule = nil
		users.DeleteRule = nil
		return app.Save(users)
	}, nil)
}
