// @file rslave_test.go
// @description Tests that recreating Yard carries an install made before the Apps disk over to /srv/yard:/srv/yard:rslave, in the container's binds and in its yard.run.binds label, and touches nothing else.
package selfupdate

import (
	"encoding/json"
	"reflect"
	"testing"
)

func recreated(t *testing.T, binds, label string) (hostBinds []any, runBinds any) {
	t.Helper()
	inspect := `{"Id":"abcdef1234567890","Config":{"Image":"old:1","Labels":{"yard.run.binds":"` + label + `"}},"HostConfig":{"Binds":` + binds + `}}`
	b, err := createBody([]byte(inspect), []byte(`{"Config":{}}`), "new:2", "new:2")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	return got["HostConfig"].(map[string]any)["Binds"].([]any), got["Labels"].(map[string]any)["yard.run.binds"]
}

func TestRecreateMakesAPlainSrvYardBindRslave(t *testing.T) {
	binds, label := recreated(t,
		`["/:/host:rslave","/srv/yard:/srv/yard","/var/run/docker.sock:/var/run/docker.sock"]`,
		"/:/host:rslave,/srv/yard:/srv/yard,/var/run/docker.sock:/var/run/docker.sock")
	if want := []any{"/:/host:rslave", "/srv/yard:/srv/yard:rslave", "/var/run/docker.sock:/var/run/docker.sock"}; !reflect.DeepEqual(binds, want) {
		t.Errorf("binds = %v", binds)
	}
	if want := "/:/host:rslave,/srv/yard:/srv/yard:rslave,/var/run/docker.sock:/var/run/docker.sock"; label != want {
		t.Errorf("label = %v", label)
	}
}

func TestRecreateLeavesOtherBindsAlone(t *testing.T) {
	// Options already there, another path, a longer path and a different target are none of this rewrite's business.
	in := `["/srv/yard:/srv/yard:ro","/srv/yard/apps:/srv/yard/apps","/srv/yard2:/srv/yard2","/srv/yard:/data"]`
	binds, label := recreated(t, in, "/srv/yard:/srv/yard:ro,/srv/yard/apps:/srv/yard/apps,/srv/yard2:/srv/yard2,/srv/yard:/data")
	var want []any
	_ = json.Unmarshal([]byte(in), &want)
	if !reflect.DeepEqual(binds, want) {
		t.Errorf("binds = %v", binds)
	}
	if label != "/srv/yard:/srv/yard:ro,/srv/yard/apps:/srv/yard/apps,/srv/yard2:/srv/yard2,/srv/yard:/data" {
		t.Errorf("label = %v", label)
	}
	// An install that already has rslave is unchanged, and running again changes nothing.
	again, l2 := recreated(t, `["/srv/yard:/srv/yard:rslave"]`, "/srv/yard:/srv/yard:rslave")
	if !reflect.DeepEqual(again, []any{"/srv/yard:/srv/yard:rslave"}) || l2 != "/srv/yard:/srv/yard:rslave" {
		t.Errorf("idempotence: %v %v", again, l2)
	}
}
