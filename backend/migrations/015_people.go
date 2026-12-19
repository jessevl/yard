// @file 015_people.go
// @description Adds the fields people need beyond a sign-in (4.6): the Linux uid, SSH and sudo for admins, the baselines that detect changes made outside Yard, and the Samba step that is still waiting.
//
// Idempotent: each field is added only if missing. No down migration, as in Drift.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		for _, f := range []core.Field{
			&core.NumberField{Name: "uid", OnlyInt: true},
			// Admins only: the keys in the marked block of authorized_keys, and whether that block is active.
			&core.BoolField{Name: "sshEnabled"},
			&core.TextField{Name: "sshKeys", Max: 20000},
			&core.BoolField{Name: "sudo"},
			// A line about a device ("Printer: drops scans into Scans") or anything the admin wants to remember.
			&core.TextField{Name: "note", Max: 200},
			// Why the person is flagged as changed outside Yard ("" = not flagged): password, samba, missing, shell, uid, partial.
			&core.TextField{Name: "externalChange", Max: 200},
			// Baselines from the last time Yard itself set the password: a short fingerprint of the Linux password hash
			// (a hash of the hash, never the hash) and Samba's "Password last set" text. A different value later means
			// somebody else changed it.
			&core.TextField{Name: "pwFingerprint", Max: 40, Hidden: true},
			&core.TextField{Name: "smbChanged", Max: 100, Hidden: true},
			// The Samba user could not be set yet (Samba is not installed); it is set at the next password change or sign-in.
			&core.BoolField{Name: "smbPending"},
			// The Linux user existed before Yard and was adopted.
			&core.BoolField{Name: "adopted"},
		} {
			if users.Fields.GetByName(f.GetName()) == nil {
				users.Fields.Add(f)
			}
		}
		return app.Save(users)
	}, nil)
}
