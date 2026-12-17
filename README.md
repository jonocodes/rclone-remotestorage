# rclone-remotestorage

A generic [rclone](https://rclone.org) backend for the [remoteStorage](https://remotestorage.io) protocol ([draft-dejong-remotestorage](https://datatracker.ietf.org/doc/draft-dejong-remotestorage/)). It targets the servers maintained today: 5apps (hosted), armadietto and RSilo, all tested. Other spec-compliant servers should work but are untested. php-remote-storage and mysteryshack are no longer maintained and aren't targeted. The end goal is `rclone mount` of a remoteStorage account as a local drive.

Status: early. Browser login, read, write, list, delete and `rclone mount` work. rclone's fstests integration suite passes against armadietto and RSilo (automated, Docker) and against a real 5apps account (manual run, 2026-12-16). Login and mount are tested end to end against armadietto and RSilo, mount also against 5apps, and login was used for real against 5apps.

## How it is built

This is an out-of-tree backend. `backend/remotestorage` is an ordinary rclone backend package, and `cmd/rclone` builds stock rclone (all backends and commands, pinned in `go.mod`) with it added. No fork of rclone is needed to use it.

This repo is the source of truth for the upstream PR too. `just upstream-sync` exports the backend into the rclone fork ([jonocodes/rclone](https://github.com/jonocodes/rclone), branch `remotestorage`, checked out at `../rclone` or `$RCLONE_FORK`) exactly as the PR adds it: the package with import paths rewritten, the test servers, the docs page, `docs/data/backends/remotestorage.yaml`, and one-line registrations in rclone's lists (`backend/all/all.go`, `PORTS.md`, `test_all/config.yaml`, README, docs index, navbar, manual). It is safe to re-run. Make changes here, then sync; don't edit the fork by hand. Files named `*_outoftree.go` stay behind: `remotestorage_outoftree.go` mutes the "no overview data found" error that out-of-tree builds log at startup, and `config_outoftree.go` stands in for `fs.ConfigInputSensitive`, which rclone gained after v1.76 (the sync swaps in the real one when the checkout has it).

## Usage

```sh
just build
./rclone-remotestorage config create myrs remotestorage user_address=alice@5apps.com
./rclone-remotestorage lsf myrs:
./rclone-remotestorage copy ./notes myrs:documents/notes
```

This build keeps its remotes in `./rclone.conf` next to the binary, not in your global rclone config, because the repo is for trying the backend out. Point `RCLONE_CONFIG` or `--config` elsewhere to override that.

Logging in looks the account up with WebFinger, opens your browser on the server's consent page, and captures the token on a local listener (`http://127.0.0.1:53682`). If that port is busy (another login running), login fails rather than use another port: the address is rclone's client_id, so the server would treat a different port as a different app. Addresses found with WebFinger must be `https` (plain `http` only for a server on this machine), so neither your password nor the token crosses the network unencrypted. Interactive `rclone config` asks the same questions. Re-run the login with `rclone config reconnect myrs:`, for example when a token expires.

- **Narrower access:** set `scope` (advanced, default `*:rw`) to a category such as `documents:rw` to limit the remote to that folder. This is a good idea for a first try on an account holding live app data.
- **No browser on this machine:** answer "n" to "Use web browser…". rclone prints an `rclone authorize "remotestorage" "…"` command to run on a machine that has a browser and this build; paste its output back. You can also paste a bearer token directly.
- **By hand:** leave `user_address` blank and give `storage_root` (the `href` of the remoteStorage link in the server's WebFinger response) and `token`. With `auth_url` (the OAuth endpoint in the same response) instead of `token`, rclone logs in with the browser: the way to use a server WebFinger can't reach, e.g. plain http on a LAN. Example: `config create myrs remotestorage storage_root=https://example.com/storage/alice token=<bearer token>`.

### What to expect

| | |
|---|---|
| Checksums | none. ETags are opaque, so sync compares sizes. |
| Modification times | can't be set. Shows the server's Last-Modified (upload time) if it sends one, else `--default-time`. |
| Empty folders | can't exist. A folder appears when a document is written below it. Listing an empty or missing folder (even an empty category) gives "directory not found", so a mistyped sync source fails instead of looking empty. |
| Copy/move on the server | not in the protocol. rclone downloads and re-uploads (the backend's Copy declines with `ErrorCantCopy`, which is what lets `mount` rename files and folders). Move is a copy plus a delete. |
| Content-Type | preserved on upload and download, which matters because remoteStorage apps rely on it. Overwriting a document keeps its existing type unless the source has a real one (not `application/octet-stream`). That includes uploads where rclone didn't know the document existed (`rcat`, `--no-check-dest`, the VFS), at the cost of one lookup per new file whose source has no type of its own. Editing an extensionless app document through `mount`, in place or by saving a temp file and renaming it over the original, keeps e.g. `application/json`. Other uploads get a type guessed from the file name. |
| Concurrent app edits | overwrite and delete use `If-Match` (`conditional_writes`, on by default), so an app's newer write fails with a conflict instead of being lost. Creating a file doesn't check: rclone expects an upload to replace whatever is there (`rcat` relies on it), so a file an app just created is overwritten. In a mount, see below. |
| `vendor = armadietto` | works around armadietto returning percent-encoded listing keys. (HEAD without Content-Length, in armadietto v0.6.4 and earlier, is detected by itself: sizes then come from listings.) Names that literally contain `%XX` can't be told apart there. |
| Long names | armadietto saves documents under their percent-encoded names, so a name must fit the disk's 255-byte limit *after* encoding: 255 ASCII letters, but only about 28 characters of a script like Burmese or Chinese (9 encoded bytes each). Longer names fail: armadietto claims success but stores nothing, which rclone reports as "object not found". RSilo had the same limit until [jonocodes/RSilo#50](https://github.com/jonocodes/RSilo/pull/50). See [upstream issues](docs/upstream-issues.md). |

## Development

You need Go, [just](https://just.systems), and Docker or podman for the test servers. The Justfile sets `CGO_ENABLED=0`. Remotes live in `rclone.conf` next to the binary, i.e. `./rclone.conf` in the repo (gitignored), never in `~/.config/rclone/rclone.conf`. The binary itself defaults to that file, however it's run, and the Justfile points `RCLONE_CONFIG` at the same file for `go test`. `RCLONE_CONFIG` or `--config` override it. Test recipes each use a fresh throwaway config. Plain `go test` would fall back to the global config, so prefer the `just` recipes.

```sh
just                    # list recipes
just test               # unit tests against an in-process fake server
just test-integration   # rclone's fstests suite against armadietto and RSilo; starts/stops both itself
just test-login         # end-to-end browser login (config create -> consent -> headless Chromium), armadietto and RSilo
just test-mount         # rclone mount, armadietto and RSilo: writes, renames, Content-Type, app edits (needs FUSE)
just test-mount rs5:rclone-test  # the same against a configured remote, in a throwaway subfolder
just test-all           # rclone's full test_all matrix, with the backend exported into a clean rclone checkout at the go.mod version
just upstream-sync      # export the backend, test servers and docs into the rclone fork (../rclone)
just upstream-test-all  # upstream-sync, then the test_all matrix in the fork at rclone master: the run the PR quotes
just test-info          # rclone test info: which names armadietto and RSilo store as-is
eval "$(just server)"   # throwaway armadietto + RCLONE_CONFIG_TESTREMOTESTORAGE_* for manual poking
```

The integration suite runs against two local servers, started and stopped automatically through rclone's convention for self-starting test servers (`fstest/testserver/init.d/`). They use ports 28642 and 28643, registered in rclone's `PORTS.md` by the sync. Their scripts use rclone's `run.bash` and `docker.bash`, copied unchanged from rclone (identical in v1.75.2 and master), which reference-count the servers so parallel test suites share them. `just server`, `test-login` and `test-mount` use separate containers: armadietto on port 18011 (`test/armadietto.sh`) and RSilo on 18012 (`test/rsilo.sh`). The RSilo one runs on the host network listening on 127.0.0.1, which keeps RSilo's dev identity on so the consent form can be approved without a login (Linux only); `just test-login armadietto` runs one server.

| Remote | Server | Covers |
|---|---|---|
| `TestRemoteStorage:` | armadietto (classic) in Docker (`armadietto-monolithic`, pinned by digest to the 2026-12-16 image) | old-style server: draft -10, no Last-Modified, no Range, its listing-name quirks (`vendor = armadietto`) |
| `TestRemoteStorageRSilo:` | [RSilo](https://github.com/jonocodes/RSilo) offline server in Docker (`ghcr.io/jonocodes/rsilo` 0.4.1, pinned by digest; SQLite + a local directory) | modern server: draft -27, Last-Modified, HEAD with Content-Length, `206` byte ranges, spec-correct item names |

The RSilo image is pinned by digest (the multi-arch image of release 0.4.1), like armadietto, so rclone's integration server tests against a fixed server that can't change under it, even though the image lives under this project's owner. To bump it, take the new release's index digest from `docker manifest inspect` or `docker image inspect --format '{{.RepoDigests}}'` (the one whose manifest lists both platforms). To test an RSilo branch: `docker build -t rsilo:dev ../RSilo && just test-rsilo-image rsilo:dev` (any image works; it runs under a separate remote name because rclone's test runner always uses the pinned script for `TestRemoteStorageRSilo:`). The token comes from RSilo's `dev-token` script, run inside the container.

## Docs

- [Research: feasibility, protocol → rclone mapping, auth, testing, upstreaming](docs/research/rclone-remotestorage-backend.md)
- [Spike: loopback implicit-grant token capture](docs/spikes/loopback-implicit-grant.md). Works with armadietto and 5apps.
- [Upstream issues](docs/upstream-issues.md): server bugs the backend works around, with repros. Filed: armadietto [#173](https://github.com/remotestorage/armadietto/issues/173), [#174](https://github.com/remotestorage/armadietto/issues/174); SeaweedFS [#11908](https://github.com/seaweedfs/seaweedfs/issues/11908) (fixed in 4.49 behind `-s3.allowBackslashInKey`). RSilo bugs were fixed in [jonocodes/RSilo#41](https://github.com/jonocodes/RSilo/pull/41) and [#50](https://github.com/jonocodes/RSilo/pull/50).
- [Upstream proposal](docs/upstream-proposal.md): the rclone issue proposing the backend for inclusion, filed as [rclone/rclone#10236](https://github.com/rclone/rclone/issues/10236).
- [rclone docs page](docs/rclone/remotestorage.md) and [backend data](docs/rclone/remotestorage.yaml): `docs/content/remotestorage.md` and `docs/data/backends/remotestorage.yaml` for the PR, in rclone's format. The YAML feeds rclone's overview and tier tables; it was made with rclone's `bin/manage_backends.py create` and `features`, then edited by hand: `Copy` is removed from `features` (the backend's Copy only declines, so mount can rename; re-running `features` adds it back), and `integration_tests` is `Unknown` until integration.rclone.org has run it. The tier (4, Experimental) and ratings are our own judgement for review to adjust. Its options section is generated from `fs.RegInfo`; regenerate it with `./rclone-remotestorage --config=/notfound help backend remotestorage` (or `make backenddocs` in rclone) after changing options.

## Waiting on upstream

Tickets we've filed and are waiting on. `just upstream-status` shows their current state. When one is fixed, drop the workaround and record the fixed version in [docs/upstream-issues.md](docs/upstream-issues.md).

| Ticket | Filed | What it is | Remove when fixed |
|---|---|---|---|
| [remotestorage/armadietto#173](https://github.com/remotestorage/armadietto/issues/173) | 2026-10-19 | Classic server's folder listings return percent-encoded item names | name decoding under `vendor = armadietto` (`armadiettoName`) |
| [remotestorage/armadietto#174](https://github.com/remotestorage/armadietto/issues/174) | 2026-10-19 | Classic server's HEAD omits Content-Length. Fixed in master 2026-12-13 ([#179](https://github.com/remotestorage/armadietto/pull/179)), not in a release yet | none since 2026-12-16: rclone uses HEAD when it has a Content-Length and falls back to the listing otherwise |
| [rclone/rclone#10647](https://github.com/rclone/rclone/pull/10647) | 2026-12-16 | Pull request adding this backend (fixes proposal [#10236](https://github.com/rclone/rclone/issues/10236), filed 2026-11-02, no maintainer reply). One commit from [jonocodes/rclone@remotestorage](https://github.com/jonocodes/rclone/tree/remotestorage), `test_all` passing | waiting for review; aiming for the v1.77 window (milestone due 2027-02-05). Push fixes to the same branch (force-push the single commit after `just upstream-sync`), don't open a new PR. Body: docs/upstream-pr.md |

Done: RSilo's item names and Range support were fixed in [jonocodes/RSilo#41](https://github.com/jonocodes/RSilo/pull/41) (merged 2026-10-20), and its offline store's long names in [#50](https://github.com/jonocodes/RSilo/pull/50) (for [#49](https://github.com/jonocodes/RSilo/issues/49), merged 2026-11-02). SeaweedFS turning `\` into `/` in S3 keys ([seaweedfs/seaweedfs#11908](https://github.com/seaweedfs/seaweedfs/issues/11908)) was fixed by the opt-in `-s3.allowBackslashInKey` flag in [#11911](https://github.com/seaweedfs/seaweedfs/pull/11911), merged 2026-10-22. It shipped in 4.49 (2026-10-23). Once the 4.49 Docker image is published, RSilo's CI should move to it and add the flag. Not filed: 5apps answering 401 instead of 403 (probably not worth filing).

## Mounting

```sh
./rclone-remotestorage mount myrs: ~/rs --vfs-cache-mode writes --dir-cache-time 30s
```

Edits made by remoteStorage apps show up once the directory cache expires (`--dir-cache-time`). Change polling via the root folder's ETag is planned. Renames of files and folders work, including programs that save to a temp file and rename it over the original.

**macOS:** `just build` sets `CGO_ENABLED=0`, and without cgo rclone has no `mount` on macOS. Use `nfsmount` instead, which uses the built-in NFS client and needs no macFUSE: `./rclone-remotestorage nfsmount myrs: ~/rs --vfs-cache-mode writes --dir-cache-time 30s` (add `--sudo` if mounting needs root). Checked by hand against 5apps on 2026-11-02: upload, file and folder renames, a TextEdit save, an edit made in Inspektor showing up, and delete all worked. For `mount` itself, install macFUSE or FUSE-T and build with `CGO_ENABLED=1 go build -tags cmount -o rclone-remotestorage ./cmd/rclone`.

Finder writes a `.DS_Store` into every folder it opens, and with `nfsmount` those reach the server. On a mount of app data they land inside apps' folders. A filter like `--exclude .DS_Store` doesn't help: it hides the file in the mount, but the file is still uploaded. With `nfsmount`, stop Finder writing them on network volumes with `defaults write com.apple.desktopservices DSDontWriteNetworkStores -bool true`, then `killall Finder`. `mount` in a cgo `cmount` build has `--noappledouble` (on by default), which blocks both `.DS_Store` and `._` files. Prefer it on macOS for app data. Neither of these has been checked here.

Use `--vfs-cache-mode writes` rather than `full` for data apps also change. `full` keeps read data in a local cache and only notices a document changed if its size did, because the cache compares sizes, modtimes and hashes and this backend has no usable modtime or hash. So with `full`, an app's edit that keeps the size the same stays invisible until the cached copy is evicted. `writes` reads from the server on every open. Fixing `full` would need rclone's VFS to compare ETags.

Conflict protection doesn't hold in a mount. A write that hits a conflict (412) is retried. Once the directory cache expires the mount picks up the app's new ETag, and the retry overwrites the app's change. The VFS doesn't track which version an edit was based on, so the backend can't prevent this.

These were found by manual runs against armadietto (2026-11-02). `just test-mount` checks the renames, Content-Type and app edits with `writes`.

## Testing against a real account

Log in to a scratch scope (the remote lands in `./rclone.conf`), then point the integration suite at it:

```sh
./rclone-remotestorage config create rs5 remotestorage user_address=<user>@5apps.com scope=rclone-test:rw
just test-remote rs5:rclone-test
```

It works in a random subfolder and removes it afterwards. Last run against 5apps (2026-12-16, on the PR commit): 85 passed, 0 failed, 34 skipped, in 87s. `just test-mount rs5:rclone-test` passed against it the same day (48s): writes, Content-Type kept, renames, app edits visible, read-only. That is one fewer pass than the local servers because `FsRootCannotChangeHost` skips itself when the remote has a path (`rs5:rclone-test`). WebFinger discovery against 5apps over https was checked the same day with a non-interactive `config create` that stops before the browser step.

## License

[MIT](LICENSE), the same as rclone, so the backend can be contributed as is. `fstest/testserver/init.d/run.bash` and `docker.bash` are copied from rclone (MIT, Copyright Nick Craig-Wood), with its notice in [`COPYING.rclone`](fstest/testserver/init.d/COPYING.rclone).
