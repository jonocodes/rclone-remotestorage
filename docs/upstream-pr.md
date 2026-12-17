# Upstream pull request

Opened 2026-12-16 as [rclone/rclone#10647](https://github.com/rclone/rclone/pull/10647) on fork commit `e493a4c61`, with the body below (the AI box ticked after the owner's read-through). The body for the rclone/rclone pull request, from fork branch `jonocodes:rclone` `remotestorage` into `rclone:master`. It follows rclone's `.github/PULL_REQUEST_TEMPLATE.md` headings exactly. Background and the reasons for opening without a maintainer reply on #10236 are in [upstream-proposal.md](upstream-proposal.md).

Before opening:

- [ ] Read every line of the fork commit (CONTRIBUTING "AI-assisted contributions": you must be able to answer review questions without the tool). Only then tick the AI box below.
- [ ] Re-run `just upstream-test-all` on the final commit and update the numbers below.
- [ ] Rebase the fork on master if it has moved (`git -C ../rclone fetch upstream && git -C ../rclone rebase upstream/master`, then re-run).
- [ ] Decide on the commit author email (the fork commit uses the global git email).

**Title:** `remotestorage: add remoteStorage backend`

---

#### What does this change do?

Adds a backend for [remoteStorage](https://remotestorage.io), an open protocol for per-user storage that web apps write to ([draft-dejong-remotestorage](https://datatracker.ietf.org/doc/draft-dejong-remotestorage/)). Accounts are hosted (5apps) or self-hosted (armadietto, RSilo). With the backend, that data can be backed up, synced, mounted and edited with local tools.

```text
backend/remotestorage/
├── remotestorage.go   # Fs/Object: list, read with Range, write, streamed upload, delete
├── auth.go            # config: WebFinger discovery, browser login (implicit grant on
│                      #   127.0.0.1:53682), rclone authorize, pasted token, or by hand
└── api/types.go       # folder listing, WebFinger and error types
fstest/testserver/init.d/
├── TestRemoteStorage        # armadietto in Docker (draft -10), port 28642
└── TestRemoteStorageRSilo   # RSilo in Docker (draft -27), port 28643
docs/content/remotestorage.md, docs/data/backends/remotestorage.yaml
```

The other files get one-line registrations only: `backend/all`, README, docs index and navbar, `bin/make_manual.py`, `fstest/test_all/config.yaml` and `PORTS.md`. Nothing outside the backend changes behaviour.

How rclone maps onto the protocol:

- **List:** `GET folder/` returns a JSON-LD listing with ETag, size, type and (from draft -11) Last-Modified.
- **Read:** `GET` with `Range`. Range support is only a MAY, so if the server sends the whole document, rclone skips to the offset (armadietto does this). webdav returns `fs.ErrorRangeIgnored` instead. Skipping keeps `mount` working on such servers; the cost is that a multi-thread download re-reads from the start in each stream, which only applies above `--multi-thread-cutoff`.
- **Write:** `PUT`, chunked for unknown sizes. Content-Type is preserved because apps rely on it: an overwrite keeps the document's type unless the source has a real one.
- **Conflicts:** overwrite and delete send `If-Match` with the last-seen ETag, so `sync` fails with a conflict instead of clobbering an app's newer write (option `conditional_writes`, on by default).
- **Not in the protocol:** hashes (ETags are opaque), setting modtimes, empty folders, server-side copy or move. `Copy` exists only to return `fs.ErrorCantCopy`, because the VFS won't rename without Copy or Move; rclone then downloads and re-uploads.
- **Server quirks:** `vendor = armadietto` handles its percent-encoded listing keys. A HEAD without Content-Length (older armadietto) falls back to the parent listing by itself.

Points I'd like your view on (also asked on the issue):

1. **Login.** Servers only offer the OAuth implicit grant, so the token arrives in the URL fragment, which `lib/oauthutil` doesn't handle. The backend runs its own loopback listener on oauthutil's port and follows its conventions (`config_is_local`, `rclone authorize`, pasted token, `config reconnect`). Happy to move this into an implicit-grant mode in `lib/oauthutil` instead.
2. **Decline-only `Copy`** for mount renames, as above (#7834 is the same problem for linkbox). `docs/data/backends/remotestorage.yaml` leaves `Copy` out of the feature list because it never copies.

I'll maintain the backend.

#### Linked issue

Fixes #10236

I linked this implementation on the issue on 2026-11-10 and have kept it rebased since; there's no maintainer reply there yet.

#### For new or changed backends

`go run ./fstest/test_all -backends remotestorage` on this branch (rebased on master `ef60470c5`), 2026-12-16: **PASS, all tests finished OK in 1m39s**, every run first try.

| Test | TestRemoteStorage (armadietto) | TestRemoteStorageRSilo |
|---|---|---|
| backend | OK | OK |
| fs/operations | OK | OK |
| fs/sync | OK | OK |
| cmd/bisync | OK | OK |
| vfs | OK | OK |

`cmd/gitannex` is in `ignoretests`, as for the other self-starting servers. golangci-lint (linux, windows, darwin, freebsd, openbsd) is clean. `make quicktest` passes except for tests this change doesn't touch that fail on my machine either way (`backend/sftp` certificate parsing, and `cmd/selfupdate` getting a 404 for the beta build). `bin/test_backend_sizes.py remotestorage`: 0.078 MiB. The backend tests also pass against a real 5apps account (85 passed, 34 skipped), and so does a scripted `rclone mount` run there (writes, renames, app edits).

**Test account:** not needed. remoteStorage is an open protocol with self-hostable servers, so the backend is tested the same way as sftp, webdav and smb: `fstest/testserver/init.d/` starts two servers in Docker. `TestRemoteStorage` runs armadietto, the reference server (an older spec revision, draft -10), and `TestRemoteStorageRSilo` runs RSilo (a modern one, draft -27). Between them they cover both the old and new protocol behaviour. Each script creates a user and gets an access token by itself, so the integration server can run both without any credentials or external service.

Disclosure: RSilo is my own server. I use it as the second test server because it implements the current draft and armadietto implements -10. The test script pins its image (`ghcr.io/jonocodes/rsilo`, release 0.4.1) by digest, so it can't change under the integration server. Happy to have it mirrored under `rclone/` or built from source instead if you prefer.

#### Checklist

- [ ] This change is trivial **OR** it has been discussed and agreed in the linked issue.
- [x] I have read the [contribution guidelines](https://github.com/rclone/rclone/blob/master/CONTRIBUTING.md#submitting-a-new-feature-or-bug-fix).
- [ ] **(If I used AI tools to help write this code)** I have read and understood the [AI-assisted contributions guidance](https://github.com/rclone/rclone/blob/master/CONTRIBUTING.md#ai-assisted-contributions), and I have tested and take ownership of this change myself.
- [x] I have added tests for all changes in this PR if appropriate.
- [x] I have added documentation for the changes if appropriate.
- [x] All commit messages are in [house style](https://github.com/rclone/rclone/blob/master/CONTRIBUTING.md#commit-messages).
- [x] **(Backend changes only)** `test_all` passes for this backend and if submitting a new backend can provide a test account for the integration tester - see [CONTRIBUTING.md](https://github.com/rclone/rclone/blob/master/CONTRIBUTING.md#integration-tests).
- [x] This Pull Request is ready for review.

---

Notes on the checklist:

- **"Discussed and agreed"** stays unticked and the "Linked issue" section says why. Ticking it would be untrue.
- **AI box:** tick it only after the read-through above. AI assistance doesn't need its own disclosure beyond this box (CONTRIBUTING asks for ownership, not a statement).
- **Test account box:** ticked because the self-starting servers replace an account; the "For new or changed backends" section explains this.
