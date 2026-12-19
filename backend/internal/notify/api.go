// @file api.go
// @description The notification settings endpoints: read (token masked), save (an empty token keeps the stored one) and send a test on each enabled channel.
package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/audit"
	"yard/internal/auth"
)

// view is what the API returns: the settings with the token masked, and whether e-mail can go out at all.
type view struct {
	Settings
	// SMTPReady is false while PocketBase has no SMTP server, so the UI can say e-mail won't arrive yet.
	SMTPReady bool `json:"smtpReady"`
}

// Routes registers the notification settings endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/settings/notifications", s.getHandler)
	rt.PUT("/api/yard/settings/notifications", s.putHandler)
	rt.POST("/api/yard/settings/notifications/test", s.testHandler)
}

func (s *Service) view() (view, error) {
	set, err := s.Load()
	if err != nil {
		return view{}, err
	}
	return view{Settings: set.Masked(), SMTPReady: s.app.Settings().SMTP.Enabled}, nil
}

func (s *Service) getHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	v, err := s.view()
	if err != nil {
		return e.InternalServerError("Could not read the notification settings.", err)
	}
	return e.JSON(http.StatusOK, v)
}

func (s *Service) putHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var in Settings
	dec := json.NewDecoder(http.MaxBytesReader(e.Response, e.Request.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return e.BadRequestError("The settings could not be read.", err)
	}
	ch, err := s.Save(in)
	if errors.Is(err, ErrInvalid) {
		return e.BadRequestError(message(err), nil)
	}
	if err != nil {
		return e.InternalServerError("Could not save the notification settings.", err)
	}
	// Left out: the ntfy topic (on a public server it is as good as a password) and the webhook's path (Slack-style
	// URLs carry their secret there). Secrets only appear as "changed".
	detail := map[string]any{"email": in.Email.Enabled, "recipients": len(in.Email.Recipients), "ntfy": in.Ntfy.Enabled,
		"ntfyServer": in.Ntfy.Server, "ntfyTokenChanged": ch.NtfyToken, "webhook": in.Webhook.Enabled,
		"webhookOrigin": Origin(in.Webhook.URL), "webhookSecretChanged": ch.WebhookSecret, "notifyResolved": in.NotifyResolved}
	if in.SMTP != nil {
		detail["smtpHost"], detail["smtpPort"], detail["smtpPasswordChanged"] = in.SMTP.Host, in.SMTP.Port, ch.SMTPPassword
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "settings.notifications", Target: "settings", IP: e.RealIP(),
		Detail: detail}); err != nil {
		return e.InternalServerError("Saved, but the change could not be audited.", err)
	}
	v, err := s.view()
	if err != nil {
		return e.InternalServerError("Could not read the notification settings.", err)
	}
	return e.JSON(http.StatusOK, v)
}

// message is the part of a validation error after "invalid notification settings: ".
func message(err error) string {
	msg := err.Error()
	prefix := ErrInvalid.Error() + ": "
	if len(msg) > len(prefix) && msg[:len(prefix)] == prefix {
		return msg[len(prefix):]
	}
	return msg
}

func (s *Service) testHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	// A body is the form as typed and not saved yet; without one the saved settings are tested.
	var draft *Settings
	if e.Request.ContentLength != 0 {
		var in Settings
		dec := json.NewDecoder(http.MaxBytesReader(e.Response, e.Request.Body, 64<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			return e.BadRequestError("The settings could not be read.", err)
		} else if err == nil {
			draft = &in
		}
	}
	res, err := s.TestWith(e.Request.Context(), draft)
	if errors.Is(err, ErrInvalid) {
		return e.BadRequestError(message(err), nil)
	}
	if err != nil {
		return e.InternalServerError("Could not read the notification settings.", fmt.Errorf("notification test: %w", err))
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "settings.notifications.test", Target: "settings", IP: e.RealIP(),
		Detail: map[string]any{"channels": len(res)}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "settings.notifications.test", "error", err)
	}
	return e.JSON(http.StatusOK, res)
}
