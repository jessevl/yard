This folder is a table of contents of the files Drift keeps next to it.

Drift stores every file as its exact bytes under blobs/, named by a hash, and keeps names, folders and dates in its
database. This folder holds the names in plain text, so a backup of the files can be read without Drift. Drift
rewrites it every night and when it stops, so the copy in a backup matches the backup.

There is one file per workspace: <workspace id>.tsv. It is UTF-8 text, one line per entry, fields separated by one
TAB. Lines that start with # are headers: the format ("# drift index v1"), the workspace name and id, when the file was
written, the column names, and a change mark Drift uses to know whether it must write again. Readers ignore header
lines they do not know.

The columns, in order:

  state     live (what you see in Drift), trash (deleted files that can still be restored) or version (an older
            version of a file; the current one is the live row).
  kind      file, dir (a folder, listed so empty folders survive) or native (a page, task list, whiteboard, base,
            smart folder or album: its content is in Drift's database, not in a file here).
  path      where the entry lives inside the workspace, with / between folders. The names are exactly the ones
            WebDAV shows. A backslash, TAB, line feed or carriage return in a name is written as \\, \t, \n, \r.
  blob      the file's bytes, as a path relative to the storage folder (the folder that holds this one), for
            example blobs/3f/3f9a... Empty for dir and native rows.
  size      bytes.
  modified  when the entry was last changed, in UTC (RFC 3339).
  note      for trash, when it was deleted; for version, the version's time and label. Otherwise empty.

Rows are sorted by state, then path.

Restoring one file by hand: find its line (grep -i 'budget' <workspace id>.tsv), then copy the file named in the blob
column to where you want it, under the name in the path column:

  cp blobs/3f/3f9a... ~/Budget.xlsx

Rebuilding every live file of one workspace into a folder (needs only a POSIX shell, awk, mkdir, dirname and cp; use ln in
place of cp to link instead of copy; entries whose names contain a backslash are skipped and reported, and native
items are not rebuilt because their content is in the database; "drift tree" does both):

#!/bin/sh
# usage: sh rebuild.sh <storage folder> <index file> <target folder>
STORAGE=$1
INDEX=$2
TARGET=$3
TAB=$(printf '\t')
mkdir -p "$TARGET"
awk -F'\t' '$1 == "live" && $2 == "dir" { print $3 }' "$INDEX" | while IFS= read -r path; do
  case "$path" in *\\*) echo "skipped (needs unescaping): $path" >&2; continue ;; esac
  mkdir -p "$TARGET/$path"
done
awk -F'\t' '$1 == "live" && $2 == "file" && $4 != "" { print $4 "\t" $3 }' "$INDEX" | while IFS="$TAB" read -r blob path; do
  case "$path" in *\\*) echo "skipped (needs unescaping): $path" >&2; continue ;; esac
  mkdir -p "$TARGET/$(dirname -- "$path")"
  cp "$STORAGE/$blob" "$TARGET/$path"
done

Run it from the storage folder:  sh rebuild.sh . index/<workspace id>.tsv /path/to/target
