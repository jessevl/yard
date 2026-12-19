// @file people_test.go
// @description Tests that access reaches Samba's lists only for people whose Samba user works (the people feature's state), that the access stays saved for the others, and that the screen is told.
package shares

import (
	"context"
	"errors"
	"strings"
	"testing"

	"yard/internal/accounts"
)

// stubPeople answers like accounts.Service.ListPeople, with a Samba state per Linux name.
type stubPeople struct {
	h      *harness
	states map[string]string
	hidden map[string]bool // people served by their hidden yp-<name> account
	err    error
}

func (s stubPeople) ListPeople(context.Context) ([]accounts.PersonSamba, error) {
	if s.err != nil {
		return nil, s.err
	}
	var out []accounts.PersonSamba
	for name, id := range s.h.ids {
		sn := name
		if s.hidden[name] {
			sn = "yp-" + name
		}
		out = append(out, accounts.PersonSamba{ID: id, LinuxName: name, Role: "member", Samba: s.states[name], SambaName: sn})
	}
	return out, nil
}

func TestOnlyPeopleWithASambaUserGetAccess(t *testing.T) {
	h := newHarness(t, true)
	h.svc.opts.People = stubPeople{h: h, states: map[string]string{"jelle": "ok", "sam": "pending", "alex": "changed"}}
	in := h.media()
	in.Access = append(in.Access, AccessInput{User: h.ids["alex"], Level: LevelRead})
	v, err := h.svc.Create(context.Background(), "u", in)
	if err != nil {
		t.Fatal(err)
	}
	conf := h.read(t, ConfPath)
	for _, want := range []string{"valid users = alex jelle", "write list = jelle", "read list = alex"} {
		if !strings.Contains(conf, want) {
			t.Errorf("yard.conf lacks %q:\n%s", want, conf)
		}
	}
	if strings.Contains(conf, "sam") {
		t.Errorf("sam has no Samba user yet but is in the settings:\n%s", conf)
	}
	// The access is kept, with the reason, so it applies as soon as sam has a password.
	states := map[string]string{}
	for _, a := range v.Access {
		states[a.LinuxName] = a.Samba
	}
	if len(v.Access) != 3 || states["sam"] != "pending" || states["alex"] != "changed" || states["jelle"] != "ok" {
		t.Errorf("access %+v", v.Access)
	}

	h.svc.opts.People = stubPeople{h: h, states: map[string]string{"jelle": "ok", "sam": "ok", "alex": "ok"}}
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if conf := h.read(t, ConfPath); !strings.Contains(conf, "valid users = alex jelle sam") {
		t.Errorf("sam is still left out once he has a Samba user:\n%s", conf)
	}
}

func TestAnUnreadablePeopleListStopsTheApplyInsteadOfGuessing(t *testing.T) {
	h := newHarness(t, true)
	if _, err := h.svc.Create(context.Background(), "u", h.media()); err != nil {
		t.Fatal(err)
	}
	before := h.read(t, ConfPath)
	h.svc.opts.People = stubPeople{h: h, err: errors.New("host unreachable")}
	if err := h.svc.Reconcile(context.Background(), "system"); err == nil {
		t.Fatal("reconcile should fail when the people cannot be read")
	}
	if h.read(t, ConfPath) != before {
		t.Error("the Samba settings changed although the people were unknown")
	}
}

// A person who opens shares as a hidden share account is named by that account in Samba's lists, and the
// people feature is asked to sync its accounts before every apply.
type renamedPeople struct {
	stubPeople
	synced *int
}

func (r renamedPeople) ListPeople(ctx context.Context) ([]accounts.PersonSamba, error) {
	ps, err := r.stubPeople.ListPeople(ctx)
	for i := range ps {
		ps[i].SambaName = "yp-" + ps[i].LinuxName
		ps[i].Samba = "ok"
	}
	return ps, err
}

func (r renamedPeople) SyncShareAccounts(context.Context, string) { *r.synced++ }

func TestSambaListsUseTheShareAccountName(t *testing.T) {
	h := newHarness(t, true)
	n := 0
	h.svc.opts.People = renamedPeople{stubPeople: stubPeople{h: h}, synced: &n}
	v, err := h.svc.Create(context.Background(), "u", h.media())
	if err != nil {
		t.Fatal(err)
	}
	conf := h.read(t, ConfPath)
	for _, want := range []string{"valid users = yp-jelle yp-sam", "write list = yp-jelle", "read list = yp-sam"} {
		if !strings.Contains(conf, want) {
			t.Errorf("yard.conf lacks %q:\n%s", want, conf)
		}
	}
	if n == 0 {
		t.Error("share accounts were not synced before the apply")
	}
	// The browser still sees the person's own name.
	for _, a := range v.Access {
		if strings.HasPrefix(a.LinuxName, "yp-") {
			t.Errorf("access shows the hidden account name: %+v", a)
		}
	}
}

func TestSharePeopleSignInWithTheirOwnNameThroughYardsUserMap(t *testing.T) {
	h := newHarness(t, true)
	h.svc.opts.People = stubPeople{h: h, states: map[string]string{"jelle": "ok", "sam": "ok", "alex": "ok"}, hidden: map[string]bool{"sam": true}}
	in := h.media()
	if _, err := h.svc.Create(context.Background(), "u", in); err != nil {
		t.Fatal(err)
	}
	if got, want := h.read(t, UserMapPath), Header+"\nyp-sam = sam\n"; got != want {
		t.Errorf("user map:\n%s\nwant:\n%s", got, want)
	}
	conf := h.read(t, ConfPath)
	if !strings.Contains(conf, "username map = "+UserMapPath) || !strings.Contains(conf, "yp-sam") {
		t.Errorf("yard.conf:\n%s", conf)
	}
	// Nobody with a hidden account any more: the map is emptied and no longer read.
	h.svc.opts.People = stubPeople{h: h, states: map[string]string{"jelle": "ok", "sam": "ok", "alex": "ok"}}
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	if got := h.read(t, UserMapPath); got != Header+"\n" {
		t.Errorf("emptied map:\n%s", got)
	}
	if strings.Contains(h.read(t, ConfPath), "username map") {
		t.Error("yard.conf still reads the map")
	}
}
