// @file selfservice.go
// @description POST /api/yard/me/password: anyone with an account changes their own password with the current one, from a minimal page with no Yard session. Open without a session; signed-in people also have PATCH /api/yard/account (member.go).
// Used by: api.go (Routes).
//
// It is open to the world's requests but not to the world: the client address must be on the home network, the
// tailnet or the box itself (network.IsPublic), attempts are limited per address and per name, every failure
// answers with the same sentence, and a person with an authenticator (every admin) must also give a code from it.
package accounts

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/gate"
	"yard/internal/network"
)

const wrongCredentials = "Name, password or code is wrong."

func (s *Service) changeOwnPassword(e *core.RequestEvent) error {
	addr := network.ClientAddr(e.Request)
	if network.IsPublic(addr) || gate.Load(s.app).OnGate(e.Request) {
		return e.ForbiddenError("This page only works from your home network or your tailnet.", nil)
	}
	var body struct {
		Name            string `json:"name"`
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
		Code            string `json:"code"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send your name, current password and new password.", err)
	}
	if !s.self.Allow("addr:"+addr) || !s.self.Allow("name:"+body.Name) {
		return e.TooManyRequestsError("Too many attempts. Wait a minute and try again.", nil)
	}
	fail := func(reason string) error {
		if err := audit.Log(s.app, audit.Entry{Actor: "anonymous", Action: "people.password_failed", Target: body.Name, IP: addr, Detail: map[string]any{"reason": reason}}); err != nil {
			return e.InternalServerError("", err)
		}
		return e.BadRequestError(wrongCredentials, nil)
	}

	r, err := s.app.FindFirstRecordByData("users", "linuxName", body.Name)
	if err != nil {
		auth.SpendPasswordCheck(body.CurrentPassword)
		return fail("unknown name")
	}
	if !r.ValidatePassword(body.CurrentPassword) {
		return fail("password")
	}
	if r.GetString("totpSecret") != "" && !s.signin.CheckCode(r, body.Code) {
		return fail("code")
	}
	if msg := validPassword(body.NewPassword); msg != "" {
		return e.BadRequestError(msg, nil)
	}
	if err := s.SetPassword(e.Request.Context(), audit.UserActor(r), addr, r, body.NewPassword, false); err != nil {
		return asHTTP(e, err)
	}
	return e.JSON(http.StatusOK, map[string]bool{"ok": true})
}
