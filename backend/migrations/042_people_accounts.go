// @file 042_people_accounts.go
// @description People become Yard records first. The role `shares` becomes `member` (a member signs in to Yard and sees only their own account, apps and shares), PocketBase may now issue a token to members, and the users collection gets what a person needs when Linux is only involved on demand: `owner` (the first admin, fixed), `linuxUser` (a real Linux user of that name exists and is managed), `login` (that user may log in with a shell), `linuxPending` (the Linux password waits for the person's next sign-in), `sambaUser` (the Samba account that serves the person's shares: the hidden share account `yp-<name>`, or an adopted Linux user) and `totpPending` (an authenticator being set up, not yet confirmed). The new collection `person_apps` {person, app, role} holds per-app roles (the access matrix).
//
// Not a data migration: no record is converted. Idempotent: each field is added only when missing, and the role values are only replaced while `shares` is still one of them. E-mail stays optional at the database (other packages create bare users in tests); Yard's own endpoints require it.
package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Roles of a person in Yard, and the only roles an app has in the suite contract.
const (
	RoleMember = "member"
	RoleOwner  = "owner"
)

func init() {
	m.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId("users")
		if err != nil {
			return err
		}
		if role, ok := users.Fields.GetByName("role").(*core.SelectField); ok {
			role.Values = []string{RoleAdmin, RoleMember}
		}
		for _, f := range []core.Field{
			&core.BoolField{Name: "owner"},
			&core.BoolField{Name: "linuxUser"},
			&core.BoolField{Name: "login"},
			&core.BoolField{Name: "linuxPending"},
			&core.TextField{Name: "sambaUser", Max: 40},
			&core.TextField{Name: "totpPending", Hidden: true},
		} {
			if users.Fields.GetByName(f.GetName()) == nil {
				users.Fields.Add(f)
			}
		}
		// PocketBase checks this rule whenever it issues a token: admins and members, nobody else.
		users.AuthRule = types.Pointer("role = '" + RoleAdmin + "' || role = '" + RoleMember + "'")
		if err := app.Save(users); err != nil {
			return err
		}

		if _, err := app.FindCollectionByNameOrId("person_apps"); err == nil {
			return nil
		}
		pa := core.NewBaseCollection("person_apps")
		pa.Fields.Add(
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
			&core.RelationField{Name: "person", Required: true, MaxSelect: 1, CollectionId: users.Id, CascadeDelete: true},
			// The app's id in the suite: drift, harbour, lighthouse or reel.
			&core.TextField{Name: "app", Required: true, Min: 1, Max: 40},
			&core.SelectField{Name: "role", Required: true, MaxSelect: 1, Values: []string{RoleOwner, RoleAdmin, RoleMember}},
		)
		pa.AddIndex("idx_person_apps_person_app", true, "person, app", "")
		return app.Save(pa)
	}, nil)
}
