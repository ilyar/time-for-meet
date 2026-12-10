# Spike report (task 2), 2026-12-10

| # | Criterion | Result |
|---|-----------|--------|
| 1 | Ephemeral message in a group edits its keyboard 20+ times in a row | **not checked**: needs a real bot token and a test group |
| 2 | 40+ buttons in one ephemeral message (agreed fallback threshold: 35) | **not checked**: same |
| 3 | Ephemeral message lives 24 h or is re-created by one tap | **not checked**: same |
| 4 | Go client can call the ephemeral methods | **pass at code level**: `github.com/go-telegram/bot` v1.31.1 (Bot API 10.5) and `github.com/mymmrac/telego` v1.14.0 have `EditEphemeralMessage{Text,Media,Caption,ReplyMarkup}` and `DeleteEphemeralMessage`. Not yet called against the real API |
| 5 | Reindexer builtin builds into a static binary and keeps data after restart | **pass on glibc**: `github.com/restream/reindexer/v5` v5.19.0, cgo, `-linkmode external -extldflags "-static"`, `ldd`: not a dynamic executable, 36 MB; the data directory survives a restart. **musl not verified**: this machine has no Alpine or musl C++ toolchain; the recipe must be re-run in the Alpine builder image (task 12) |

## Reindexer builtin recipe (what actually worked)

1. The Go module ships `cpp_src`, but the binding links `libreindexer` from `build/cpp_src` and does not build it.
   `script/build-libreindexer.sh` builds `libreindexer.a` with CMake (about 10 minutes on 4 cores; ANN indexes `builtin`, so no BLAS/faiss; rocksdb, tcmalloc, jemalloc, openssl, libunwind off).
2. The binding hardcodes `-lrocksdb -lomp -lbz2 -llz4 -lzstd` for POSIX, so unused ones are provided as empty stub archives.
3. `CGO_ENABLED=1 CGO_LDFLAGS=... go build -ldflags '-linkmode external -extldflags "-static" -s -w' -trimpath`.
4. glibc static prints linker warnings about `getaddrinfo` and `getpwnam_r`; musl removes them, which is one more reason to build on Alpine.

Note for the plan: the libreindexer build is slow, so the builder image must be cached (build libreindexer in its own Docker layer).
