// @file diskguard_test.go
// @description The wording of the missing-disk answer and the nil check.
package diskguard

import "testing"

func TestCheckAndWording(t *testing.T) {
	var none Func
	if err := none.Check([]string{"/mnt/x"}); err != nil {
		t.Fatal(err)
	}
	f := Func(func(p []string) []string { return nil })
	if err := f.Check([]string{"/mnt/x"}); err != nil {
		t.Fatal(err)
	}
	for names, want := range map[string]string{
		"data1":            "Disk data1 is not ready. Connect it, then try again.",
		"data1,data2":      "Disks data1 and data2 are not ready. Connect them, then try again.",
		"data1,data2,usb1": "Disks data1, data2 and usb1 are not ready. Connect them, then try again.",
	} {
		var ns []string
		for _, n := range splitComma(names) {
			ns = append(ns, n)
		}
		err := Func(func([]string) []string { return ns }).Check([]string{"/mnt/data1/x"})
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v", names, err)
		}
		if e, ok := As(err); !ok || len(e.Names) != len(ns) {
			t.Errorf("As: %v", err)
		}
	}
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return out
}
