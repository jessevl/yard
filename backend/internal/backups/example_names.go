// @file example_names.go
// @description The example box's Drift index of file names (`yard.backup.index`) and the stored files it names, in the fake restic, so the restore screen can be built and shown by name without a real Drift.
// Used by: example.go.
package backups

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

type exampleName struct {
	state, kind, path string
	size              int64
	modified          string
	note              string
}

// exampleDrift is what the example Drift holds: a family workspace and a personal one.
var exampleDrift = map[string][]exampleName{
	"familyws0000001": {
		{"live", "dir", "Photos", 0, "2026-09-02T10:00:00Z", ""},
		{"live", "dir", "Photos/2024", 0, "2024-12-30T10:00:00Z", ""},
		{"live", "dir", "Photos/2024/Summer holiday", 0, "2024-08-20T10:00:00Z", ""},
		{"live", "file", "Photos/2024/Summer holiday/IMG_1001.jpg", 4_800_000, "2024-08-02T09:14:00Z", ""},
		{"live", "file", "Photos/2024/Summer holiday/IMG_1002.jpg", 4_100_000, "2024-08-02T09:16:00Z", ""},
		{"live", "file", "Photos/2024/Summer holiday/IMG_1003.jpg", 3_700_000, "2024-08-03T11:41:00Z", ""},
		{"live", "file", "Photos/2024/Summer holiday/Beach video.mp4", 182_000_000, "2024-08-03T12:02:00Z", ""},
		{"live", "dir", "Photos/2025", 0, "2025-12-30T10:00:00Z", ""},
		{"live", "file", "Photos/2025/Birthday cake.jpg", 5_100_000, "2025-05-17T15:20:00Z", ""},
		{"live", "dir", "Documents", 0, "2026-03-02T09:00:00Z", ""},
		{"live", "dir", "Documents/Taxes", 0, "2026-03-02T09:00:00Z", ""},
		{"live", "file", "Documents/Taxes/2024 return.pdf", 482_113, "2026-03-02T09:14:55Z", ""},
		{"live", "file", "Documents/Taxes/2025 return.pdf", 511_204, "2026-03-04T18:30:00Z", ""},
		{"live", "file", "Documents/Home insurance policy.pdf", 1_204_000, "2025-11-12T08:00:00Z", ""},
		{"live", "native", "Documents/Weekend plans.dpage", 2_020, "2026-11-30T16:10:00Z", ""},
		{"live", "native", "Tasks/Groceries.dtasks", 134, "2026-12-07T19:00:00Z", ""},
		{"live", "dir", "Empty folder", 0, "2026-10-01T10:00:00Z", ""},
		{"live", "file", "Pancakes recipe.txt", 812, "2026-02-14T07:30:00Z", ""},
		{"trash", "file", "Documents/Old lease.pdf", 320_450, "2023-05-01T10:00:00Z", "2026-11-29T07:45:31Z"},
		{"version", "file", "Documents/Taxes/2024 return.pdf", 479_000, "2026-02-27T10:00:00Z", "2026-02-27T10:00:00Z first draft"},
	},
	"personalws00001": {
		{"live", "dir", "Music", 0, "2026-01-10T10:00:00Z", ""},
		{"live", "file", "Music/Song one.mp3", 9_400_000, "2026-01-10T10:00:00Z", ""},
		{"live", "file", "Notes.txt", 2_048, "2026-06-01T10:00:00Z", ""},
	},
}

var exampleWorkspaceName = map[string]string{"familyws0000001": "Family", "personalws00001": "Personal"}

// exampleDriftFiles returns the index files and the stored files they name, keyed by snapshot path below storage.
func exampleDriftFiles(storage string) map[string][]byte {
	files := map[string][]byte{}
	for id, rows := range exampleDrift {
		var b strings.Builder
		fmt.Fprintf(&b, "# drift index v1\n# workspace: %s\n# id: %s\n# written: 2026-12-08T04:30:00Z\n# columns: state kind path blob size modified note\n", exampleWorkspaceName[id], id)
		for _, r := range rows {
			blob := ""
			if r.kind == "file" {
				sum := sha256.Sum256([]byte(r.state + r.path))
				blob = "blobs/" + hex.EncodeToString(sum[:1]) + "/" + hex.EncodeToString(sum[:])
				files[storage+"/"+blob] = []byte("This is an example file of the example box: " + r.path + "\n")
			}
			fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", r.state, r.kind, EscapeIndex(r.path), blob, r.size, r.modified, EscapeIndex(r.note))
		}
		files[storage+"/index/"+id+".tsv"] = []byte(b.String())
	}
	return files
}
