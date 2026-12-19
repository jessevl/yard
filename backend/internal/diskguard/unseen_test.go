// @file unseen_test.go
// @description The guard's sentences: a disk that is away is not mounted, a disk that is mounted whose apps folder Yard cannot see needs Yard restarted, and both can be named at once.
package diskguard

import (
	"reflect"
	"testing"
)

func TestUnseenDiskHasItsOwnSentence(t *testing.T) {
	f := Func(func([]string) []string { return []string{"away", UnseenPrefix + "fast"} })
	err := f.Check([]string{"/srv/yard/apps/x"})
	e, ok := As(err)
	if !ok {
		t.Fatalf("no error: %v", err)
	}
	if !reflect.DeepEqual(e.Names, []string{"away", "fast"}) || !reflect.DeepEqual(e.Unseen, []string{"fast"}) {
		t.Errorf("names = %v unseen = %v", e.Names, e.Unseen)
	}
	want := "Disk away is not ready. Connect it, then try again. Disk fast is ready, but Yard cannot see its apps folder. Restart Yard."
	if e.Error() != want {
		t.Errorf("message = %q", e.Error())
	}
	if got := Plain([]string{UnseenPrefix + "fast", "x"}); !reflect.DeepEqual(got, []string{"fast", "x"}) {
		t.Errorf("plain = %v", got)
	}
}
