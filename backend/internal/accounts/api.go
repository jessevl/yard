// @file api.go
// @description The people endpoints under /api/yard/people (contract: docs/api/people.md) and the own-password endpoint.
// Used by: internal/server (wiring).
//
// Every handler starts with auth.RequireAdmin except POST /api/yard/me/password (selfservice.go). Host changes run on a
// context that outlives the request, so a browser that goes away halfway through can't leave an account half-made.
package accounts

import (
	"context"
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/gate"
	"yard/internal/network"
)

// Routes registers the endpoints.
func (s *Service) Routes(r *router.Router[*core.RequestEvent]) {
	r.GET("/api/yard/people", s.list)
	r.POST("/api/yard/people", s.create)
	r.POST("/api/yard/people/adopt", s.adopt)
	r.POST("/api/yard/people/scan", s.scan)
	r.PATCH("/api/yard/people/{id}", s.update)
	r.POST("/api/yard/people/{id}/password", s.resetPassword)
	r.POST("/api/yard/people/{id}/totp", s.resetTOTP)
	r.POST("/api/yard/people/{id}/accept", s.accept)
	r.POST("/api/yard/people/{id}/remove", s.remove)
	r.POST("/api/yard/me/password", s.changeOwnPassword)
	// What a member can reach: their own account and shares, all RequireUser.
	r.GET("/api/yard/account", s.getAccount)
	r.PATCH("/api/yard/account", s.patchAccount)
	r.POST("/api/yard/account/two-step", s.twoStepStart)
	r.POST("/api/yard/account/two-step/confirm", s.twoStepConfirm)
	r.DELETE("/api/yard/account/two-step", s.twoStepOff)
	r.GET("/api/yard/account/shares", s.myShares)
}

// asHTTP turns an error from the service into the response: a Problem keeps its status, message and steps.
func asHTTP(e *core.RequestEvent, err error) error {
	var p *Problem
	if errors.As(err, &p) {
		data := map[string]any{}
		if len(p.Steps) > 0 {
			data["steps"] = p.Steps
		}
		return e.JSON(p.Status, map[string]any{"status": p.Status, "message": p.Message, "data": data})
	}
	return e.InternalServerError("", err)
}

// hostCtx is the context for host work: the request's values, but not its cancellation.
func hostCtx(e *core.RequestEvent) context.Context { return context.WithoutCancel(e.Request.Context()) }

type listResponse struct {
	People       []Person `json:"people"`
	Found        []Found  `json:"found"`
	SystemHidden int      `json:"systemHidden"`
}

func (s *Service) list(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return s.respondList(e)
}

func (s *Service) respondList(e *core.RequestEvent) error {
	res, snap, err := s.Scan(hostCtx(e), "system")
	if err != nil {
		return e.InternalServerError("Could not read the accounts on this box.", err)
	}
	recs, err := s.records()
	if err != nil {
		return e.InternalServerError("", err)
	}
	out := listResponse{People: make([]Person, 0, len(recs)), Found: res.Found, SystemHidden: res.System}
	if out.Found == nil {
		out.Found = []Found{}
	}
	for _, r := range recs {
		out.People = append(out.People, s.view(r, snap, e.Auth.Id))
	}
	return e.JSON(http.StatusOK, out)
}

func (s *Service) scan(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return s.respondList(e)
}

type personBody struct {
	LinuxName string            `json:"linuxName"`
	Name      string            `json:"name"`
	Email     string            `json:"email"`
	Role      string            `json:"role"`
	Password  string            `json:"password"`
	Note      string            `json:"note"`
	Login     string            `json:"login"`
	SSHKeys   []string          `json:"sshKeys"`
	Shares    map[string]string `json:"shares"`
}

type createdResponse struct {
	Person     Person   `json:"person"`
	TOTPSecret string   `json:"totpSecret,omitempty"`
	OTPAuthURL string   `json:"otpauthUrl,omitempty"`
	Warnings   []string `json:"warnings"`
}

func (s *Service) create(e *core.RequestEvent) error { return s.add(e, false) }
func (s *Service) adopt(e *core.RequestEvent) error  { return s.add(e, true) }

func (s *Service) add(e *core.RequestEvent, adopt bool) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body personBody
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send the person's details.", err)
	}
	c, err := s.Create(hostCtx(e), audit.UserActor(e.Auth), network.ClientAddr(e.Request), NewPerson{
		LinuxName: body.LinuxName, Name: body.Name, Email: body.Email, Role: body.Role, Password: body.Password, Note: body.Note,
		Login: body.Login, SSHKeys: body.SSHKeys, Shares: body.Shares, Adopt: adopt,
	})
	if err != nil {
		return asHTTP(e, err)
	}
	resp := createdResponse{Person: c.Person, Warnings: c.Warnings}
	if resp.Warnings == nil {
		resp.Warnings = []string{}
	}
	if c.TOTP != nil {
		resp.TOTPSecret, resp.OTPAuthURL = c.TOTP.Secret, c.TOTP.OTPAuthURL
	}
	return e.JSON(http.StatusCreated, resp)
}

func (s *Service) update(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Name       *string            `json:"name"`
		Note       *string            `json:"note"`
		Email      *string            `json:"email"`
		Role       *string            `json:"role"`
		Login      *string            `json:"login"`
		SSHEnabled *bool              `json:"sshEnabled"`
		SSHKeys    *[]string          `json:"sshKeys"`
		Shares     *map[string]string `json:"shares"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send the changes.", err)
	}
	p, err := s.Update(hostCtx(e), e.Auth, network.ClientAddr(e.Request), e.Request.PathValue("id"), Patch{
		Name: body.Name, Note: body.Note, Email: body.Email, Role: body.Role, Login: body.Login, SSHEnabled: body.SSHEnabled,
		SSHKeys: body.SSHKeys, Shares: body.Shares,
	})
	if err != nil {
		return asHTTP(e, err)
	}
	return e.JSON(http.StatusOK, p)
}

func (s *Service) resetPassword(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := gate.HomeOnly(s.app, e); err != nil {
		return err
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Send the new password.", err)
	}
	r, prob := s.person(e.Request.PathValue("id"))
	if prob != nil {
		return asHTTP(e, prob)
	}
	if err := s.SetPassword(hostCtx(e), audit.UserActor(e.Auth), network.ClientAddr(e.Request), r, body.Password, r.Id == e.Auth.Id); err != nil {
		return asHTTP(e, err)
	}
	return e.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (s *Service) resetTOTP(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := gate.HomeOnly(s.app, e); err != nil {
		return err
	}
	t, err := s.ResetTOTP(e.Auth, network.ClientAddr(e.Request), e.Request.PathValue("id"))
	if err != nil {
		return asHTTP(e, err)
	}
	return e.JSON(http.StatusOK, t)
}

func (s *Service) accept(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	p, err := s.Accept(hostCtx(e), e.Auth, network.ClientAddr(e.Request), e.Request.PathValue("id"))
	if err != nil {
		return asHTTP(e, err)
	}
	return e.JSON(http.StatusOK, p)
}

func (s *Service) remove(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var body struct {
		Confirm    string `json:"confirm"`
		MoveHomeTo string `json:"moveHomeTo"`
		// Apps: per installed suite app, "keep" or "delete" the person's things there.
		Apps map[string]string `json:"apps"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Type the person's name to confirm.", err)
	}
	res, err := s.Remove(hostCtx(e), e.Auth, network.ClientAddr(e.Request), e.Request.PathValue("id"), Removal{Confirm: body.Confirm, MoveHomeTo: body.MoveHomeTo, Apps: body.Apps})
	if err != nil {
		return asHTTP(e, err)
	}
	return e.JSON(http.StatusOK, res)
}
