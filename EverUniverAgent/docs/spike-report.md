# Spike report (task 2), 2026-12-10

| # | Criterion | Result |
|---|-----------|--------|
| 1 | Ephemeral message in a group edits its keyboard 20+ times in a row | **pass**: 25 consecutive `editEphemeralMessageReplyMarkup` calls in a real supergroup, all ok, 0.4-0.9 s each, no 429 |
| 2 | 40+ buttons in one ephemeral message (agreed fallback threshold: 35) | **pass**: 40 inline buttons (4 per row) sent and rendered ("visible only to you"); a tap on a button arrived as `callback_query` and the keyboard was updated |
| 3 | Ephemeral message lives 24 h or is re-created by one tap | **NOT VERIFIED (not a pass)**: still editable 565 s after sending. 24 h not verified; the re-create-by-one-tap fallback is available because a card button tap always allows a new ephemeral message |
| 4 | Go client can call the ephemeral methods | **code level only, not a pass against the real API for the library**: the thin client in `internal/agent/telegram.go` does call the real API (verified live): `github.com/go-telegram/bot` v1.31.1 (Bot API 10.5) and `github.com/mymmrac/telego` v1.14.0 have `EditEphemeralMessage{Text,Media,Caption,ReplyMarkup}` and `DeleteEphemeralMessage`. Not yet called against the real API |
| 5 | Reindexer builtin builds into a static binary and keeps data after restart | **pass on glibc**: `github.com/restream/reindexer/v5` v5.19.0, cgo, `-linkmode external -extldflags "-static"`, `ldd`: not a dynamic executable, 36 MB; the data directory survives a restart. **musl**: the Alpine build of `libreindexer` and the static `tfm` binary succeeds in CI (images workflow), but the resulting image has never been started, so persistence of the musl build after a container restart is unverified |

## Reindexer builtin recipe (what actually worked)

1. The Go module ships `cpp_src`, but the binding links `libreindexer` from `build/cpp_src` and does not build it.
   `script/build-libreindexer.sh` builds `libreindexer.a` with CMake (about 10 minutes on 4 cores; ANN indexes `builtin`, so no BLAS/faiss; rocksdb, tcmalloc, jemalloc, openssl, libunwind off).
2. The binding hardcodes `-lrocksdb -lomp -lbz2 -llz4 -lzstd` for POSIX, so unused ones are provided as empty stub archives.
3. `CGO_ENABLED=1 CGO_LDFLAGS=... go build -ldflags '-linkmode external -extldflags "-static" -s -w' -trimpath`.
4. glibc static prints linker warnings about `getaddrinfo` and `getpwnam_r`; musl removes them, which is one more reason to build on Alpine.

Note for the plan: the libreindexer build is slow, so the builder image must be cached (build libreindexer in its own Docker layer).

## Observed facts about ephemeral messages (real API, 2026-12-10)

- `sendMessage` with `ephemeral_message_parameters {receiver_user_id, callback_query_id}` works in a supergroup. The result has `message_id: 0` and a separate `ephemeral_message_id`; edits use `editEphemeralMessageReplyMarkup {chat_id, receiver_user_id, ephemeral_message_id, reply_markup}`.
- A tap on a button inside an ephemeral message arrives as a normal `callback_query`; `message.ephemeral_message_id` and `message.receiver_user` identify it, so callback handling needs no stored message map.
- The `getUpdates` stream also shows the group migrating to a supergroup (chat id changes): the agent must handle `migrate_to_chat_id`.
- Script: `script/spike/ephemeral_spike.py` (reads the bot token from the environment, never writes it).

## Decision

Criteria 1 and 2 pass, so the main path (ephemeral picker in the group) stays and plan B is not triggered. Criterion 3 (24 h) stays open; mitigation is already designed: the picker is re-created with one tap on the card.

## Corrections after the independent audit

- Criterion 3 stays open until the 24-hour check is actually run; the earlier "pass" wording was too strong.
- Criterion 4: the thin client works against the real API; the third-party libraries were only inspected for method names.
- Found in the live run and now handled: `migrate_to_chat_id` (a group becoming a supergroup moves cards to the new chat id), `BOT_NOT_ADMIN` for ephemeral messages sent without a tap.
