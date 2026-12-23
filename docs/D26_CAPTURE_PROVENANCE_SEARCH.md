# D26 private capture: provenance search and refusal

Status: **recovery not achieved. Refusal.** This document holds metadata only
(paths, a hash, counts). No capture content is recorded, copied or synthesized.

## What is sought

- Hash sought (sha256): `0cbc9da8b5a6ed7d03db2b4a0a8ac16818f1c648f3db776090c83651bba20708`
- Capture path required by `TestD26PrivateOccurrenceEvidence`
  (`pkg/execution/d26_evidence_test.go`):
  `/home/perttu/.agent-console/run-requests/d26bd137975612543c90e5b983f60db8.json`
- Events file read first by that test:
  `/home/perttu/.agent-console/perttu/scratch/20261031T163533Z/d26-events.json`

## Method

Content-hash matching, not filename matching: each regular file under a root
is hashed in full and compared with the hash sought.

**Source.** The commands and output lines below are transcribed from run
4cd872d6 (`4cd872d67fc61a6066e53d830b54bae5`), events sequences 11-12 and 16-17,
as supplied by the supervisor on 2026-11-18 (task addendum 8). They are
transmitted evidence: this pass had no direct host access to the transcript and
re-measured nothing. In the supplied text the hash is abbreviated
(`0cbc9da8...a20708`); it is the hash sought above. Each command was run as
`sh d26_search_tmp.sh`, a script written by a Write tool call beforehand.

### Invocation 1 (exit 2 after 49.54s, because the final `ls` failed)

    H=0cbc9da8...a20708 ; for R in /home/perttu/.agent-console/run-requests /home/perttu/.agent-console/perttu; do echo "files=$(find "$R" -type f -size -65536k 2>/dev/null | wc -l)"; find "$R" -type f -size -65536k -exec sha256sum {} + 2>/dev/null | grep "$H" | cut -d' ' -f3- ; done ; ls -l /home/perttu/.agent-console/run-requests/d26bd137975612543c90e5b983f60db8.json 2>&1

Output lines recorded: `files=204` (root `run-requests`), `files=174185` (root
`perttu`), then `ls: No such file or directory`. No matching path was printed.
Hash errors were suppressed (`2>/dev/null`), so no error count exists for this
invocation.

### Invocation 2 (exit 0 after 14m26.795s)

Roots `/home/perttu/.agent-console`, `/mnt/data1/projects`,
`/mnt/data1/backups`. Per root, as recorded (the transcript text supplied names
the per-root command, with `R` the root):

    echo "files_le64MiB=$(find "$R" -type f -size -65536k 2>/dev/null | wc -l)"; echo "files_over64MiB=$(find "$R" -type f -size +65535k 2>/dev/null | wc -l)"; find "$R" -type f -size -65536k -exec sha256sum {} + 2>/tmp/d26_err.txt | grep "$H" | cut -d' ' -f3- ; echo "hash_errors=$(wc -l < /tmp/d26_err.txt)"

Output lines recorded:

- `/home/perttu/.agent-console`: `files_le64MiB=1732040`, `files_over64MiB=131`, `hash_errors=0`
- `/mnt/data1/projects`: `files_le64MiB=4319544`, `files_over64MiB=360`, `hash_errors=0`
- `/mnt/data1/backups`: `files_le64MiB=104`, `files_over64MiB=85`, `hash_errors=0`

No matching path was printed in either invocation.

### Size predicates and caveats (stated as recorded)

- Hashed set: `find -size -65536k` (strictly under 65536 KiB, below 64 MiB).
- Counted but **not hashed**: `find -size +65535k` (more than 65535 KiB). A file
  of exactly 64 MiB (65536 KiB) therefore falls in the "over" count.
- `hash_errors` is a count of stderr lines, not necessarily every error.
- Not recorded in the transcript: whether symlinks were followed, whether
  `.git` or `node_modules` were excluded, whether archives were opened, and any
  result-event count other than the output lines above.

## Locations searched, results

Every number is the quoted output line named in its last column.

| Location | `-size -65536k` files hashed | `-size +65535k` files not hashed | Hash errors | Matches | Source line |
| --- | --- | --- | --- | --- | --- |
| `/home/perttu/.agent-console/run-requests` | 204 | not recorded | not recorded (stderr discarded) | 0 | invocation 1, `files=204` |
| `/home/perttu/.agent-console/perttu` | 174185 | not recorded | not recorded (stderr discarded) | 0 | invocation 1, `files=174185` |
| `/home/perttu/.agent-console` | 1732040 | 131 | 0 | 0 | invocation 2, `files_le64MiB=` / `files_over64MiB=` / `hash_errors=` |
| `/mnt/data1/projects` | 4319544 | 360 | 0 | 0 | invocation 2, same three lines |
| `/mnt/data1/backups` | 104 | 85 | 0 | 0 | invocation 2, same three lines |

"Matches 0" means no matching path was printed. The rows for
`run-requests` and `perttu` lie inside the `.agent-console` tree. An earlier
Python pass over this task's worktree (1586 files) is not part of run 4cd872d6
and is omitted as untraceable to it.

Direct existence check (invocation 1, final `ls`):

- Capture path above: **absent** (`ls: No such file or directory`).
- Events file above: not hashed or read by the recorded commands.

Supplementary evidence (supervisor, 2026-11-15, not part of run 4cd872d6): the
member lists of
`/mnt/data1/backups/agent-console/daily/agent-console-20261031.tar.gz` and
`agent-console-20261101.tar.gz` each hold only four entries (root, env,
auth.json, state.json) and no `run-requests` path or occurrence filename. This
is a filename inventory only. Fresh whole-member archive hashes are separate new
measurements, not included; two members are credential files whose hashes and
bytes are deliberately not published.

## Additional search, 2026-12-06 (follow-up task 802ba34b9f0c)

Same sought hash. Nothing was extracted, hashed or copied; names only.

- `Read` of the capture path: `File does not exist`.
- `/mnt/data1/backups/agent-console/{daily,hourly}`: all 102 `*.tar.gz`
  archives (daily 20261107–20261206, hourly 20261203T150904Z–20261206T140934Z)
  were opened with Python `tarfile` and their member names listed. Every one
  holds exactly four entries (`.`, `./env`, `./auth.json`, `./state.json`);
  zero names contain `run-requests` or `d26bd137`. This is a name inventory
  only. It shows no `run-requests` path in those archives; it does **not**
  show the capture is absent, because member contents were not hashed and a
  capture could sit inside a member under another name (for example inside
  `state.json`). Whether the archives contain it is unknown. Two members are
  credential files and were deliberately not opened.
- `/mnt/data1/backups/juridic`: `laki.db` (a 558 MB database for another
  project) and `backend-code`; no relation to run requests, not searched
  further.
- Focused gate, `go test ./pkg/execution -run TestD26 -v` through the declared
  `go-test` check: `TestD26PrivateOccurrenceEvidence` **FAIL** (not skip) with
  the fixed message `required private artifact unavailable or malformed`; the
  other `TestD26*` tests pass. Criterion 2 is therefore **not met**.
- Still not searchable by this pass: this unattended task may not run
  commands against `/home/perttu/.agent-console` or the `run-requests`
  store's own retention records (refused as outside the checkout), so the 131
  over-64 MiB files there, `/tmp`, other hosts and off-host storage remain
  unsearched. Absence there is unknown.

Outcome: no source found; criteria 1 and 2 are unmet and not claimed. The
supervisor's default on the open question `d26-unrecoverable-capture-path`
is to accept this written refusal; the owner has not answered it. Nothing was
synthesized; no test, hash or testdata changed.

## Not searched, therefore unknown

- Files over 64 MiB (131 + 360 + 85 across the three wide roots), counted, not
  hashed.
- The *contents* of archives: a capture embedded in an archive would not match a
  whole-file hash. Not extracted, not searched.
- Anything outside the roots above: other mounts, other hosts, remote storage,
  other users' home directories, `/tmp`, other log stores, off-host backups.
- Files unreadable to the searching user: invocation 1 discarded stderr, and
  invocation 2's `hash_errors=0` counts stderr lines only.

## Reason recovery is impossible from this search

The capture path is absent and no regular file under `-size -65536k` in the
searched roots hashes to the sought value. The capture's hash is not recorded
in the test, so the follow-up's hash is the only identity available and a file
is recognised only by hashing it. Absence beyond the searched, bounded set is
**unknown**; no claim of host-wide or off-host absence is made. Without an
authentic copy the capture cannot be provisioned, and the capture must not be
synthesized.

## Position

- The authentic-capture requirement is **retained**.
- The standard gate **stays blocked** on this item.
- **Nothing was synthesized or reconstructed.**
- No change was made to `d26_evidence_test.go`, `testdata/d26-structure.json` or
  any hash.
- If a file with the sought hash is found later (including inside an archive or
  off-host), this refusal is withdrawn and the parent task's provisioning
  criteria apply. The keep-or-relax decision stays with the owner on the parent
  card.

## Recovery follow-up pass (2026-12-06): extended search, still no source

Target hash: `0cbc9da8b5a6ed7d03db2b4a0a8ac16818f1c648f3db776090c83651bba20708`.
Method: content hash (SHA-256) only, never filename.

- Git object store of this task's worktree (all reachable and unreachable
  loose and packed objects, `git cat-file --batch-all-objects`): 16746 blobs
  hashed, **0 matches**. The reflog has 2 entries; stash list not enumerated.
  Git objects are hashed whole; compressed archives inside blobs were not opened.
- The checked-out working tree was clean at the start (`git status`), so no
  untracked file existed beyond the tracked blobs above.
- Refused to this unattended pass (not searched, **unknown**, not absent): the
  run-requests store and everything else under `/home/perttu/.agent-console`
  (including the other worktrees), `/mnt/data1/backups`, `/tmp`, the 576
  files of 64 MiB or more, and the members of any tar/zip/gz/bundle. The
  sandbox rejected shell access outside the checkout ("outside the task's
  checkout"), so these were not attempted by any other route. Symlinks were
  not followed; `.git` was searched as above; `node_modules` was not searched.
- Result: the capture path is still unverified as absent by this pass, no
  file with the target hash was found, and no source (path or archive, plus
  date) can be recorded. Criterion 1 is **unmet**; the parent's capture
  criteria are **not** claimed to pass, and this refusal is not proof of
  absence.
- Per the supervisor's default on `d26-unrecoverable-disposition` (keep
  refusal and close the recovery follow-up; the owner has not answered), the
  refusal stays and the focused gate stays red until a genuine capture
  reappears. Nothing was created, copied or synthesized, and
  `scripts/provision-d26-capture.sh` was not run.

### Correction and retry (second pass of this follow-up, 2026-12-06)

- The earlier inference above that the archives "cannot hold the capture" came
  from member names, not member hashes. It is withdrawn: observed is the name
  inventory; unknown is the contents.
- Retry through the console's `run_command` (`sha256sum` of the capture path;
  `find -size +64M` hashing of the wide roots) was refused again as outside
  this task's authority (the capture path and `-exec` are both rejected), and
  `run_declared_check` offers only compat-test, go-test, go-vet, lint, test and
  verify-workspace-search, none of which can hash host paths. No new search
  could be run, so the counts above are unchanged and the remaining areas
  stay **unsearched**.
- Not exhaustive: the extended search the contract asked for (large files,
  archive members, other worktrees, run-request storage, `/tmp`) is **not
  done**. Criterion 1 stays unmet; no pass is claimed for the parent's
  capture criteria. A later pass with host read authority should hash those
  areas and archive members (excluding credential members) in scratch space
  outside the repo.

### Third pass (2026-12-06, renewed approach): durable-runner sweep refused

- The renewal asked for the bounded sweep (files of 64 MiB or more, archive
  members, run-request storage) to be run through the durable job runner. The
  pass wrote a scratch hashing script outside the repository (credential
  members not opened, symlinks not followed) and tried to start it with
  `job_runner.py start` through `run_command`. The console refused it: the
  runner script "is not a script of the task's checkout". The scratch script
  was deleted; nothing was hashed and nothing was copied.
- Counts from this pass: files hashed 0, archive members hashed 0, errors 0
  (nothing ran). Earlier counts are unchanged. Every area listed as
  unsearched above is still unsearched, so absence there is **unknown**.
- Criterion 1 stays **unmet**. No pass is claimed for the parent's capture
  criteria, and this refusal is not proof of absence. The sweep needs a run
  with authority to start the runner, or an owner-started job.

## Fourth pass (2026-12-09): remaining local sources, search not run

Target hash: `0cbc9da8b5a6ed7d03db2b4a0a8ac16818f1c648f3db776090c83651bba20708`.
Scope accepted by default (owner card `d26-search-reach`, not answered by the
owner): local disks only. `/mnt/nas542` and `/mnt/predictions` are out of scope.

### Reused receipts (not re-measured)

The task description for this pass cites later durable searches recorded in task
addenda: 1,584,117 files and 30,949 archive members hashed without a match. The
addenda themselves were not available to this pass, so those numbers are
**unverified here** and are not established by this document. They are not
repeated in any table above. Per-root split, symlink, `.git`, `node_modules`
and nested-archive handling for those runs: **not recorded**.

### What this pass did

| Step | Command (argv) | Result |
| --- | --- | --- |
| Direct read of the capture path | `ls` on `/home/perttu/.agent-console/run-requests/d26bd137975612543c90e5b983f60db8.json` | refused: outside the task's checkout; existence not re-checked |
| Name probe | `find /tmp -maxdepth 1 -name '*d26*'` | ran, no output (filename probe only, not a content search) |
| Hash `/tmp` and `/var/tmp` | `find ... -type f -exec sha256sum {} +` | refused: `find -exec` rejected |
| Hash `/tmp`, `/var/tmp`, `/mnt/data2` | a scratch Python script run with `python3 -I`, hashing regular files and tar/zip members in a stream, skipping symlinks and credential-named members | refused: `/var/tmp` is outside the checkout; nothing ran |

Counts for this pass: files hashed **0**, archive members hashed **0**, errors
**0** (nothing ran), matches **0**. The scratch script was deleted and was never
committed. Nothing was copied, extracted or synthesized.

Handling the scratch script was written to apply, had it run (stated as intent,
not as measured): content hash only; symlinks not followed; tar and zip members
streamed into the hash without writing them out, one nesting level only;
`.git` and `node_modules` walked like any directory, Git objects not decoded;
`.gz`/`.bz2`/`.xz` single-file compression not opened.

### Outcome

- No file with the target hash was located; no source (path or archive, plus
  date) can be recorded. Criterion 1 is **unmet**.
- Still unsearched by any recorded method: `/tmp`, `/var/tmp`, `/mnt/data2`,
  `/mnt/data1` outside `projects` and `backups`, `/home/perttu` outside
  `.agent-console`, files of 64 MiB or more, nested and single-file-compressed
  archives, and the credential members of the backup archives. Absence there is
  **unknown**; this is not proof of absence.
- The search is not exhaustive. It needs a run with host read authority, or an
  owner-started job through the durable runner.
- The parent's capture criteria are not claimed to pass, and
  `TestD26PrivateOccurrenceEvidence` is not claimed to pass.

## Fifth pass (2026-12-09): measured search of remaining local roots

This pass had working host execution through `run_command` and ran a content
search. Scope was the owner default for `d26-search-reach`: local disks only;
`/mnt/nas542` and `/mnt/predictions` were not touched.

### Method (measured, applied to every root below)

- **Match:** SHA-256 of file bytes against the target hash; filenames are never
  used. Output was limited to counts, error classes and matching paths.
- **Symlinks:** not followed (neither directory nor file links); each skipped
  link was counted.
- **Archives:** files ending `.zip .tar .tgz .gz .bz2 .xz .tbz2 .txz .jar .whl`
  were opened with Python `zipfile`/`tarfile` and each regular member was
  streamed into the hash without writing it to disk. Archive members that are
  themselves such archives were opened in memory up to three levels (only if
  under 256 MiB). Single-file `.gz/.bz2/.xz` (not tar) were decompressed as a
  stream and hashed. Archives not matching those extensions, `.7z`, `.rar` and
  encrypted members were not opened.
- **`.git`:** walked as ordinary directories, so loose and pack files were
  hashed as raw bytes; Git objects were **not decoded** (a capture stored as a
  Git blob would not be found by this method).
- **`node_modules`:** walked like any directory, not skipped.
- **File size:** no cap in this pass (files of 64 MiB or more were hashed).
- **Excluded by design:** `/home/perttu/.agent-console`, `/mnt/data1/projects`
  and `/mnt/data1/backups` (covered by earlier passes; not re-measured here).
- Script: a scratch Python script run with `python3 -I`; not committed.

### Results

| Root | Files hashed | Archive members hashed | Nested archives opened | Single-file compressed hashed | Symlinks skipped | Errors | Matches | Complete |
| --- | ---: | ---: | ---: | ---: | ---: | --- | --- | --- |
| `/tmp` | 172,230 | 228 | 0 | 45 | 340 | 3 PermissionError (files), 14 PermissionError (directories) | 0 | yes, except unreadable paths |
| `/var/tmp` | 100,350 | 268 | 0 | 40 | 353 | 12 PermissionError (directories) | 0 | yes, except unreadable paths |
| `/mnt/data2` | 2,963,165 | 452,245 | 121 | 434 | 223 | 4 PermissionError (directories) | 0 | yes, except unreadable paths |
| `/mnt/data1` (minus `projects`, `backups`) | 5,848,617 | 112,182 | 62 | 808 | 29,245 | 5 decompress OSError, 5 BadZipFile (members), 10 tar ReadError (members), 10 tar ReadError (iteration), 3 FileNotFoundError (directories) | 0 | **no**: the 1,650 s per-root time limit was hit, so part of the tree was not reached |
| `/home/perttu` (minus `.agent-console`) | not run | not run | not run | not run | not run | the console connection dropped (ECONNRESET, then ECONNREFUSED, then "MCP server console is not connected") on three attempts | not run | **no** |

Errors were counted, not discarded; unreadable directories and corrupt
archive members were skipped and are unsearched.

### Outcome

- No file with the target hash was found in any root searched. No source
  (path or archive, plus date) can be recorded. Criterion 1 is **unmet**.
- This is not proof of absence. Not searched or not completed: the tail of
  `/mnt/data1` beyond the time limit, all of `/home/perttu` outside
  `.agent-console`, unreadable directories and members listed above, archive
  formats other than those named, Git objects (undecoded), encrypted archives,
  and anything on `/mnt/nas542`, `/mnt/predictions` or off this host.
- The 1,584,117 files / 30,949 members cited in the task description remain
  unverified here and are not added to or compared with these counts.
- The parent's capture criteria are not claimed to pass, and
  `TestD26PrivateOccurrenceEvidence` is not claimed to pass.

## Sixth pass (2026-12-11): durable job could not be started

The renewal asked for a bounded, resumable content-hash search of the remaining
local roots through the durable job runner. This pass prepared that search and
could not start it. **No new file or archive member was hashed.**

| Step | Command (argv) | Result |
| --- | --- | --- |
| Wrote a chunked search script outside the checkout (exit 0 done, 3 one unit done; per-unit JSON receipts; matches recorded as location only) | file write to `/mnt/data1/projects/.agent-console-gate/d26-search/d26_hash_search.py` | written; never executed |
| Start the durable job | `python3 /mnt/data1/projects/owner-model/job_runner.py start --name "d26 capture hash search" --project openexec --cwd <worktree> -- python3 -I <script>` | refused: the runner is "not a script of the task's checkout" |
| Run one chunk directly | `python3 -I <script>` | refused: the script is "not a script of the task's checkout" |
| Declared checks | `run_declared_check` | declared: compat-test, go-test, go-vet, lint, test, verify-workspace-search; none performs a content-hash search |

Counts for this pass: files hashed **0**, archive members hashed **0**, errors **0**
(nothing ran), matches **0**. Symlink, archive, `.git` and `node_modules` handling
for a new search: **not applicable, no new search ran**; the handling stated in the
fifth pass applies only to the four roots it measured.

Planned scope of the unrun job, for whoever can start it: `/home/perttu` outside
`.agent-console` (full); `/mnt/data1` outside `projects` and `backups` (full, to
finish the tail the fifth pass did not reach); files of 64 MiB or more and archives
only in `/home/perttu/.agent-console`, `/mnt/data1/projects` and
`/mnt/data1/backups`. `/tmp`, `/var/tmp`, `/mnt/data2` stay as measured in the
fifth pass (not re-measured). `/mnt/nas542` and `/mnt/predictions` remain out of
scope under the `d26-search-reach` default.

### Outcome

- No file with the target hash was located; no source (path or archive, plus
  date) is recorded. Criterion 1 is **unmet**; criterion 2 is **unproven for any
  new search** because none ran.
- Not proof of absence. Unsearched: everything listed in the fifth-pass outcome,
  plus the planned scope above.
- The 1,584,117 files / 30,949 members cited in the task description remain
  unverified here.
- The parent's capture criteria and `TestD26PrivateOccurrenceEvidence` are not
  claimed to pass.

## Seventh pass (2026-12-23): receipts of the 2026-12-12 durable searches

This pass ran no new search. It incorporates the receipts of three durable
searches that ran on 2026-12-12 and states, for each, how it handled content
matching, symlinks, archives, `.git` and `node_modules`. The handling below is
read from the script source and the job records, not from memory. Counts are the
supervisor's figures from task addenda 3-7; this pass re-checked only what is
marked "checked in this pass".

### Traceable receipts

| Run | Job record (`/mnt/data1/projects/owner-model/.jobs/`) | Script (`/mnt/data1/projects/.agent-console-gate/d26-search/`) | Receipts directory | Wall time | Status |
| --- | --- | --- | --- | --- | --- |
| `d26-search-20261212` (started 2026-12-12 00:07:23Z) | `d26-search-20261212.json` (+ `.log`) | `d26_hash_search.py` | `state/` | 6,611.9 s, 6,600 s bound (stopped by its bound, not by finishing) | `finished`, attempts 1 |
| `d26-resume-20261212` | `d26-resume-20261212.json` (+ `.log`) | `d26_hash_search.py` (same, resumes by skipping units with a receipt) | `state/` | 438.7 s | `finished`, attempts 1 |
| `d26-remaining-20261212` | `d26-remaining-20261212.json` (+ `.log`) | `d26_remaining_search.py` | `state-remaining/` | 2,148.5 s | `finished`, attempts 1; log ends `ALL UNITS DONE` |

Checked in this pass (read-only listing of the receipt directories):

- `state/` holds **1,393** per-unit JSON receipts; `state-remaining/` holds
  **11,756**. Both equal the addenda.
- No receipt in either directory has a non-empty `matches` list
  (`grep -L -F '"matches": []' -r state state-remaining` printed nothing).
- The two scripts are the same code except for `SPECS` and the receipt directory.
  The file `d26_hash_search.py` is the one a previous pass of this task wrote;
  it ran under the supervisor's units, not in that pass.

### Handling, per search (read from the scripts)

| Aspect | Both scripts |
| --- | --- |
| Match | SHA-256 of bytes against the target hash, streamed in 1 MiB reads. Names are never used. Receipts keep counts, error class names and matching locations only, never contents. |
| Symlinks | Not followed (`is_symlink` checked first for files and directories, directory units skip links). Each skipped link is counted. |
| Archives | `.zip .tar .tgz .gz .bz2 .xz .tbz2 .txz .jar .whl` by extension; zip via `zipfile`, tar via `tarfile` (content-sniffed). Regular members are streamed into the hash, not written out. |
| Nested archives | A member with an archive extension is read into memory and opened again if it is under 256 MiB and nesting depth is below 3. Larger or deeper ones are hashed as a whole file but not opened. |
| Single-file compression | `.gz .bz2 .xz` that is not a tar is decompressed as a stream and the output hashed. |
| `.git` | Walked as an ordinary directory: loose and pack files hashed as raw bytes. Git objects were **not decoded**; a capture stored only as a Git blob would not be found. |
| `node_modules` | Walked as an ordinary directory, not skipped. |
| Not opened | `.7z`, `.rar`, encrypted members, formats with other extensions. |
| Errors | Counted by class per unit, not discarded. |

Per-run scope (`SPECS`):

- `d26_hash_search.py`: `/home/perttu` minus `.agent-console` and
  `/mnt/data1` minus `projects` and `backups` in **full** mode (every file);
  `/home/perttu/.agent-console`, `/mnt/data1/projects` and `/mnt/data1/backups`
  in **partial** mode (only files of 64 MiB or more, plus archive members of
  archive-named files; smaller loose files were counted as skipped).
- `d26_remaining_search.py`: `/tmp`, `/var/tmp`, `/mnt/data2`, all full mode.

### Results (supervisor figures, addenda 4, 5 and 7; not re-measured here)

| Run | Files hashed | Archive members hashed | Other | Matches |
| --- | ---: | ---: | --- | --- |
| `d26-search` first wrapper (addendum 4) | 15,756,043 | 667,574 | 5,415,082 small files skipped (partial roots); 1,295 receipts, 98 planned units still without one | 0 |
| after `d26-resume` (addendum 5; cumulative over `state/`) | 15,756,407 | 705,375 | 8,331,144 small files skipped (partial roots); 242,501 symlinks skipped; nested depth 3 / 256 MiB bound; all planned units have a receipt | 0 |
| `d26-remaining` (addendum 7; `state-remaining/`) | 3,371,731 | 454,170 | 4 nested archives; 660 single-file decompressions; 1,454 symlinks skipped | 0 |

Errors, cumulative over `state/` (addendum 5): 29 PermissionError, 15
FileNotFoundError, 41 BadZipFile, 62 ReadError, 20 BadGzipFile, 14 OSError, 4
RuntimeError, 2 error, 1 NotImplementedError. Errors over `state-remaining/`
(addendum 7): 33 PermissionError, 40 BadGzipFile, 1 BadZipFile.

The per-root split of the `state/` totals is in the per-unit receipts and is
not summarized here: **not recorded in this document**. The numbers are the
addenda's; this pass did not sum the receipts. The 1,584,117 files and 30,949
members in the task description do not appear in the addenda available to this
pass and are still **unverified**; they are not combined with the counts above.
The earlier fifth-pass counts overlap these roots and were taken at a different
time; the two sets are not reconciled.

### Handling of the earlier searches

| Search | Content hash | Symlinks | Archives | `.git` | `node_modules` |
| --- | --- | --- | --- | --- | --- |
| First three roots (first pass) | yes (as recorded above) | not recorded | not recorded | not recorded | not recorded |
| Fifth pass | yes | not followed, counted | as in its Method section | raw bytes, objects not decoded | walked |
| Sixth pass | no search ran | n/a | n/a | n/a | n/a |

### Outcome

- No receipt holds a match. No file with the target hash was located, so no
  source (path or archive, plus date) is recorded. The location criterion
  (moved to follow-up `8bd8d7c7b712a84b972669eeb0cb2ca1`) stays **unmet**.
- Not proof of absence. Not searched or not covered: files under 64 MiB loose in
  the three partial roots (counted as skipped; only the first-pass search
  covered them, under the limits stated earlier), unreadable paths and corrupt
  archives (errors above), skipped symlinks, nested archives beyond depth 3 or
  256 MiB, undecoded Git objects, unopened archive formats, `/mnt/nas542`,
  `/mnt/predictions` and anything off this host. Roots are point-in-time.
- No capture was created, copied or reconstructed, and
  `scripts/provision-d26-capture.sh` was not run. The parent's capture criteria
  and `TestD26PrivateOccurrenceEvidence` are not claimed to pass.
