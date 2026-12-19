# Samples of an app's index of file names

`ash2684wmhzmo6v.tsv` (workspace "Personal"), `bg5is3ocm0py146.tsv` (workspace "Family") and `drift-index-README.txt` are
**real output** of Drift's `drift index`. To make them again:

1. In a Drift checkout: `cd backend && go build -o drift ./cmd/drift`
2. `DRIFT_ADMIN_EMAIL=owner@example.com DRIFT_ADMIN_PASSWORD=... drift serve --dir <empty folder> --http 127.0.0.1:<free port>`
3. With the API (sign in at `/api/collections/users/auth-with-password`): `POST /api/folders/ensure` for the folders
   (`Docs`, `Docs/Tax returns`, `Holiday photos 2024/Day 1`, `Empty folder`, `Music`), `POST /api/uploads/batch` for the files
   (names with spaces and an accent, the same bytes under two names, a second upload of `budget.txt` with `conflict=replace`
   for a second version), `DELETE /api/items/<id>` for the trashed `old notes.txt`, a page through
   `POST /api/collections/items/records`, and a second workspace "Family" with one file.
4. Stop Drift, run `drift index --dir <folder>`; the files are `<folder>/storage/index/<workspace id>.tsv`.

Drift's name rules refuse a TAB, a backslash and control characters in a name, so the API cannot produce the escapes the
format defines. `hostile.tsv` is therefore **written by hand** to the format's rules: escaped TAB, backslash, newline in
paths, workspace name and notes, paths that climb out (`../../etc/escape.txt`), an absolute path, unsafe `blob` values,
a page, damaged rows and unknown headers. `future.tsv` (version 2) and `notindex.tsv` are the refusal cases.
The goldens next to them (`*.golden`) are what the parser and the folder listing made of them; `go test -update` rewrites them.
