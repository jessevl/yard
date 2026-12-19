// @file avahi_test.go
// @description Tests for the avahi calls: the exact D-Bus calls PublishNames and ResolveName send, replacement and rollback of the entry group, collisions, validation, and the fake.
package sysbus

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// avahiCaller scripts avahi: it records "path method args" and answers like the daemon would.
type avahiCaller struct {
	sent   []string
	groups int
	// states are the GetState answers, in order; the last one repeats.
	states []int32
	// setHostNameErr is returned by Server.SetHostName.
	setHostNameErr error
	// addFail fails AddAddress for this name.
	addFail string
	// stateErr, when set, is returned by GetState instead of a state.
	stateErr error
	// freeErr, when set, is returned by EntryGroup.Free.
	freeErr error
	// resolve answers ResolveHostName with an address; a name that is missing gets avahi's timeout error.
	resolve map[string]string
}

func (a *avahiCaller) Call(_ context.Context, dest string, path dbus.ObjectPath, method string, args []any, out ...any) error {
	if dest != avahiDest {
		return fmt.Errorf("unexpected destination %s", dest)
	}
	method = strings.TrimPrefix(method, "org.freedesktop.Avahi.")
	a.sent = append(a.sent, fmt.Sprintf("%s %s %v", path, method, args))
	switch method {
	case "Server.EntryGroupNew":
		a.groups++
		return dbus.Store([]any{dbus.ObjectPath(fmt.Sprintf("/Client1/EntryGroup%d", a.groups))}, out...)
	case "Server.SetHostName":
		return a.setHostNameErr
	case "EntryGroup.AddAddress":
		if a.addFail != "" && args[3] == a.addFail {
			return dbus.Error{Name: "org.freedesktop.Avahi.CollisionError", Body: []any{"collision"}}
		}
	case "EntryGroup.Free":
		return a.freeErr
	case "EntryGroup.GetState":
		if a.stateErr != nil {
			return a.stateErr
		}
		st := int32(2)
		if len(a.states) > 0 {
			st, a.states = a.states[0], a.states[1:]
			if len(a.states) == 0 {
				a.states = []int32{st}
			}
		}
		return dbus.Store([]any{st}, out...)
	case "Server.ResolveHostName":
		addr := a.resolve[args[2].(string)]
		if addr == "" {
			return dbus.Error{Name: avahiTimeoutErr, Body: []any{"timeout"}}
		}
		return dbus.Store([]any{int32(2), int32(0), args[2], int32(0), addr, uint32(0)}, out...)
	}
	return nil
}

func newAvahiSystem(a *avahiCaller) *System {
	s := newSystem(a, Options{}, nil)
	s.pollEvery = time.Millisecond
	return s
}

func TestPublishNamesSendsAddressRecordsWithoutReverse(t *testing.T) {
	a := &avahiCaller{states: []int32{1, 1, 2}}
	s := newAvahiSystem(a)
	if err := s.PublishNames(context.Background(), "system", []string{"orchard.local", "photos.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/ Server.EntryGroupNew []",
		"/Client1/EntryGroup1 EntryGroup.AddAddress [-1 0 16 orchard.local 192.168.1.5]",
		"/Client1/EntryGroup1 EntryGroup.AddAddress [-1 0 16 photos.local 192.168.1.5]",
		"/Client1/EntryGroup1 EntryGroup.Commit []",
		"/Client1/EntryGroup1 EntryGroup.GetState []",
		"/Client1/EntryGroup1 EntryGroup.GetState []",
		"/Client1/EntryGroup1 EntryGroup.GetState []",
	}
	if !reflect.DeepEqual(a.sent, want) {
		t.Fatalf("sent:\n%s\nwant:\n%s", strings.Join(a.sent, "\n"), strings.Join(want, "\n"))
	}
}

func TestPublishNamesReplacesThePreviousGroup(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ctx := context.Background()
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5", "fd00::5"}); err != nil {
		t.Fatal(err)
	}
	a.sent = nil
	if err := s.PublishNames(ctx, "system", []string{"b.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	// The old group goes first: avahi refuses to publish a name twice from one host.
	if len(a.sent) < 2 || a.sent[0] != "/Client1/EntryGroup1 EntryGroup.Free []" || a.sent[1] != "/ Server.EntryGroupNew []" {
		t.Fatalf("sent %v", a.sent)
	}
	// An empty list withdraws everything.
	a.sent = nil
	if err := s.PublishNames(ctx, "system", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.sent, []string{"/Client1/EntryGroup2 EntryGroup.Free []"}) {
		t.Fatalf("withdraw sent %v", a.sent)
	}
}

func TestPublishNamesIPv6UsesTheInet6Protocol(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	if err := s.PublishNames(context.Background(), "system", []string{"a.local"}, []string{"fd00::5"}); err != nil {
		t.Fatal(err)
	}
	if a.sent[1] != "/Client1/EntryGroup1 EntryGroup.AddAddress [-1 1 16 a.local fd00::5]" {
		t.Fatalf("sent %v", a.sent)
	}
}

func TestPublishNamesCollisionKeepsThePreviousSet(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ctx := context.Background()
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	a.states = []int32{3, 2} // probing ends in a collision once, then the old set is accepted again
	a.sent = nil
	err := s.PublishNames(ctx, "system", []string{"a.local", "tv.local"}, []string{"192.168.1.5"})
	if !errors.Is(err, ErrNameTaken) {
		t.Fatalf("err = %v", err)
	}
	// The failed group (2) was freed and the previous set (a.local only) published again as group 3.
	joined := strings.Join(a.sent, "\n")
	if !strings.Contains(joined, "EntryGroup2 EntryGroup.Free") || !strings.Contains(joined, "EntryGroup3 EntryGroup.AddAddress [-1 0 16 a.local 192.168.1.5]") {
		t.Fatalf("sent:\n%s", joined)
	}
	if strings.Contains(joined, "EntryGroup3 EntryGroup.AddAddress [-1 0 16 tv.local") {
		t.Error("the bad name was republished")
	}
}

func TestPublishNamesAddFailureFreesTheGroup(t *testing.T) {
	a := &avahiCaller{addFail: "b.local"}
	s := newAvahiSystem(a)
	err := s.PublishNames(context.Background(), "system", []string{"a.local", "b.local"}, []string{"192.168.1.5"})
	if err == nil || !strings.Contains(err.Error(), "b.local") {
		t.Fatalf("err = %v", err)
	}
	if last := a.sent[len(a.sent)-1]; last != "/Client1/EntryGroup1 EntryGroup.Free []" {
		t.Errorf("last call %q", last)
	}
}

func TestPublishNamesValidates(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ok := []string{"192.168.1.5"}
	bad := []struct {
		names, addrs []string
	}{
		{[]string{"Photos.local"}, ok}, {[]string{"photos"}, ok}, {[]string{"a.b.local"}, ok}, {[]string{"a b.local"}, ok},
		{[]string{"a.local", "a.local"}, ok}, {[]string{"a.local"}, nil}, {[]string{"a.local"}, []string{"not-an-ip"}},
		{[]string{"a.local"}, []string{"127.0.0.1"}}, {[]string{"a.local"}, []string{"0.0.0.0"}},
	}
	for i, c := range bad {
		if err := s.PublishNames(context.Background(), "system", c.names, c.addrs); !errors.Is(err, ErrInvalidName) {
			t.Errorf("case %d: err = %v", i, err)
		}
	}
	if len(a.sent) != 0 {
		t.Errorf("invalid input reached avahi: %v", a.sent)
	}
}

func TestSetMDNSHostNameCallsAvahiAndIsAudited(t *testing.T) {
	var got []Record
	a := &avahiCaller{}
	s := newSystem(a, Options{Audit: func(r Record) { got = append(got, r) }}, nil)
	if err := s.SetMDNSHostName(context.Background(), "user:abc", "pear"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/ Server.SetHostName [pear]"}; !reflect.DeepEqual(a.sent, want) {
		t.Fatalf("sent %v, want %v", a.sent, want)
	}
	if len(got) != 1 || got[0].Action != ActionSetMDNSHostName || got[0].Target != "pear" {
		t.Fatalf("audit %+v", got)
	}
	a.setHostNameErr = dbus.Error{Name: "org.freedesktop.Avahi.InvalidOperationError", Body: []any{"The requested operation is invalid because redundant"}}
	if err := s.SetMDNSHostName(context.Background(), "user:abc", "pear"); err != nil {
		t.Errorf("a name avahi already has is not a failure: %v", err)
	}
	if err := s.SetMDNSHostName(context.Background(), "user:abc", "bad name"); err == nil {
		t.Error("an invalid label was sent")
	}
}

func TestPublishNamesIsAudited(t *testing.T) {
	var got []Record
	a := &avahiCaller{}
	s := newSystem(a, Options{Audit: func(r Record) { got = append(got, r) }}, nil)
	s.pollEvery = time.Millisecond
	if err := s.PublishNames(context.Background(), "user:abc", []string{"a.local", "b.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Actor != "user:abc" || got[0].Action != ActionPublishNames || got[0].Target != "a.local,b.local" || got[0].Err != "" {
		t.Fatalf("audit %+v", got)
	}
}

func TestResolveName(t *testing.T) {
	a := &avahiCaller{resolve: map[string]string{"tv.local": "192.168.1.50"}}
	s := newAvahiSystem(a)
	ctx := context.Background()
	addr, found, err := s.ResolveName(ctx, "tv.local")
	if err != nil || !found || addr != "192.168.1.50" {
		t.Fatalf("%q %v %v", addr, found, err)
	}
	if want := "/ Server.ResolveHostName [-1 -1 tv.local -1 0]"; a.sent[0] != want {
		t.Errorf("sent %q, want %q", a.sent[0], want)
	}
	// Nobody answers: avahi's timeout error means the name is free, not that the lookup failed.
	if _, found, err := s.ResolveName(ctx, "free.local"); found || err != nil {
		t.Errorf("free name: %v %v", found, err)
	}
	if _, _, err := s.ResolveName(ctx, "bad name"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("err = %v", err)
	}
}

func TestFakeAvahi(t *testing.T) {
	f := NewFake(Options{})
	ctx := context.Background()
	f.SetLANName("tv.local", "192.168.1.50")
	if addr, found, _ := f.ResolveName(ctx, "tv.local"); !found || addr != "192.168.1.50" {
		t.Errorf("lan name: %q %v", addr, found)
	}
	if err := f.PublishNames(ctx, "system", []string{"orchard.local", "tv.local"}, []string{"192.168.1.5"}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("err = %v", err)
	}
	if names, _ := f.PublishedNames(); len(names) != 0 {
		t.Errorf("published %v after a refusal", names)
	}
	if err := f.PublishNames(ctx, "system", []string{"photos.local", "orchard.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	names, addrs := f.PublishedNames()
	if !reflect.DeepEqual(names, []string{"orchard.local", "photos.local"}) || !reflect.DeepEqual(addrs, []string{"192.168.1.5"}) {
		t.Errorf("published %v %v", names, addrs)
	}
	if addr, found, _ := f.ResolveName(ctx, "photos.local"); !found || addr != "192.168.1.5" {
		t.Errorf("own name: %q %v", addr, found)
	}
	if err := f.PublishNames(ctx, "system", []string{"Bad.local"}, []string{"192.168.1.5"}); !errors.Is(err, ErrInvalidName) {
		t.Errorf("err = %v", err)
	}
}

func TestPublishServicesSendsAddServiceInItsOwnGroup(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	svcs := []Service{
		{Name: "orchard", Type: ServiceSMB, Port: 445},
		{Name: "orchard", Type: ServiceTimeMachine, Port: 9, Text: []string{"dk0=adVN=Time Machine,adVF=0x82"}},
	}
	if err := s.PublishServices(context.Background(), "system", svcs); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/ Server.EntryGroupNew []",
		"/Client1/EntryGroup1 EntryGroup.AddService [-1 -1 0 orchard _smb._tcp   445 []]",
		"/Client1/EntryGroup1 EntryGroup.AddService [-1 -1 0 orchard _adisk._tcp   9 [[100 107 48 61 97 100 86 78 61 84 105 109 101 32 77 97 99 104 105 110 101 44 97 100 86 70 61 48 120 56 50]]]",
		"/Client1/EntryGroup1 EntryGroup.Commit []",
		"/Client1/EntryGroup1 EntryGroup.GetState []",
	}
	if !reflect.DeepEqual(a.sent, want) {
		t.Fatalf("sent\n%s\nwant\n%s", strings.Join(a.sent, "\n"), strings.Join(want, "\n"))
	}
	// The next set replaces the first: the old group is freed first.
	if err := s.PublishServices(context.Background(), "system", nil); err != nil {
		t.Fatal(err)
	}
	if last := a.sent[len(a.sent)-1]; last != "/Client1/EntryGroup1 EntryGroup.Free []" {
		t.Errorf("last call %q", last)
	}
}

func TestPublishServicesValidation(t *testing.T) {
	s := newAvahiSystem(&avahiCaller{})
	bad := [][]Service{
		{{Name: "x", Type: "_ssh._tcp", Port: 22}},
		{{Name: "", Type: ServiceSMB, Port: 445}},
		{{Name: "x", Type: ServiceSMB, Port: 445, Text: []string{"nokey"}}},
		{{Name: "x", Type: ServiceSMB, Port: 445}, {Name: "x", Type: ServiceSMB, Port: 445}},
	}
	for i, svcs := range bad {
		if err := s.PublishServices(context.Background(), "system", svcs); !errors.Is(err, ErrInvalidName) {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

func TestFakePublishServices(t *testing.T) {
	f := NewFake(Options{})
	if err := f.PublishServices(context.Background(), "u", []Service{{Name: "orchard", Type: ServiceSMB, Port: 445}}); err != nil {
		t.Fatal(err)
	}
	if got := f.PublishedServices(); len(got) != 1 || got[0].Type != ServiceSMB {
		t.Errorf("published %v", got)
	}
}

// unknownObject is what the system bus answers for an entry group path a restarted avahi-daemon no longer knows.
var unknownObject = dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownObject", Body: []any{"doesn't exist"}}

func TestNamesPublishedFollowsTheEntryGroup(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ctx := context.Background()
	// Nothing published and nothing wanted: nothing is missing, and avahi is not asked.
	if live, err := s.NamesPublished(ctx); err != nil || !live || len(a.sent) != 0 {
		t.Fatalf("empty: %v %v sent %v", live, err, a.sent)
	}
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	a.sent = nil
	if live, err := s.NamesPublished(ctx); err != nil || !live {
		t.Fatalf("established: %v %v", live, err)
	}
	if !reflect.DeepEqual(a.sent, []string{"/Client1/EntryGroup1 EntryGroup.GetState []"}) {
		t.Fatalf("sent %v", a.sent)
	}
	// Registering counts as published: avahi is probing and will announce.
	a.states = []int32{groupRegistering}
	if live, _ := s.NamesPublished(ctx); !live {
		t.Error("registering reported as lost")
	}
	// A collision withdrew them: not published, but the group still exists and the next publish frees it.
	a.states = []int32{groupCollision}
	if live, err := s.NamesPublished(ctx); err != nil || live {
		t.Fatalf("collision: %v %v", live, err)
	}
	a.states = nil
	a.sent = nil
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	if a.sent[0] != "/Client1/EntryGroup1 EntryGroup.Free []" {
		t.Fatalf("collided group not freed: %v", a.sent)
	}
}

func TestNamesPublishedAfterAvahiRestarted(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ctx := context.Background()
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	a.stateErr = unknownObject
	if live, err := s.NamesPublished(ctx); err != nil || live {
		t.Fatalf("restarted: %v %v", live, err)
	}
	// The dead group is forgotten: publishing again does not free it (that call would fail) and builds a new one.
	a.stateErr, a.sent = nil, nil
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	if a.sent[0] != "/ Server.EntryGroupNew []" {
		t.Fatalf("sent %v", a.sent)
	}
	if live, err := s.NamesPublished(ctx); err != nil || !live {
		t.Fatalf("republished: %v %v", live, err)
	}
}

func TestNamesPublishedBusErrorKeepsTheGroup(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ctx := context.Background()
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	// Not an answer about the group (the bus timed out): the group may still be live, so it is kept and freed later.
	a.stateErr = errors.New("connection reset")
	if _, err := s.NamesPublished(ctx); err == nil {
		t.Fatal("bus error swallowed")
	}
	a.stateErr, a.sent = nil, nil
	if err := s.PublishNames(ctx, "system", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.sent, []string{"/Client1/EntryGroup1 EntryGroup.Free []"}) {
		t.Fatalf("sent %v", a.sent)
	}
}

func TestServicesPublishedAfterAvahiRestarted(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ctx := context.Background()
	if err := s.PublishServices(ctx, "system", []Service{{Name: "orchard", Type: ServiceSMB, Port: 445}}); err != nil {
		t.Fatal(err)
	}
	a.sent = nil
	if live, err := s.ServicesPublished(ctx); err != nil || !live {
		t.Fatalf("established: %v %v", live, err)
	}
	if !reflect.DeepEqual(a.sent, []string{"/Client1/EntryGroup1 EntryGroup.GetState []"}) {
		t.Fatalf("sent %v", a.sent)
	}
	a.stateErr = unknownObject
	if live, err := s.ServicesPublished(ctx); err != nil || live {
		t.Fatalf("restarted: %v %v", live, err)
	}
	// The names group is separate: it was never published, so nothing is missing there.
	if live, err := s.NamesPublished(ctx); err != nil || !live {
		t.Fatalf("names: %v %v", live, err)
	}
}

func TestFakeRestartAvahi(t *testing.T) {
	f := NewFake(Options{})
	ctx := context.Background()
	if err := f.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	if err := f.PublishServices(ctx, "system", []Service{{Name: "orchard", Type: ServiceSMB, Port: 445}}); err != nil {
		t.Fatal(err)
	}
	f.RestartAvahi()
	names, _ := f.PublishedNames()
	if n, _ := f.NamesPublished(ctx); n || len(names) != 0 || len(f.PublishedServices()) != 0 {
		t.Fatalf("after restart: names %v services %v", names, f.PublishedServices())
	}
	if s, _ := f.ServicesPublished(ctx); s {
		t.Fatal("services still reported published")
	}
	if err := f.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.NamesPublished(ctx); !n {
		t.Fatal("republished names reported lost")
	}
}

func TestWithdrawingNamesWhileAvahiIsGoneSucceeds(t *testing.T) {
	a := &avahiCaller{}
	s := newAvahiSystem(a)
	ctx := context.Background()
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	// avahi-daemon was stopped: its groups died with it, so there is nothing to withdraw and no error.
	a.freeErr = dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown", Body: []any{"gone"}}
	if err := s.PublishNames(ctx, "system", nil, nil); err != nil {
		t.Fatalf("withdraw with avahi gone: %v", err)
	}
	// Any other failure is still an error.
	if err := s.PublishNames(ctx, "system", []string{"a.local"}, []string{"192.168.1.5"}); err != nil {
		t.Fatal(err)
	}
	a.freeErr = errors.New("connection reset")
	if err := s.PublishNames(ctx, "system", nil, nil); err == nil {
		t.Error("a bus error while withdrawing was swallowed")
	}
}
