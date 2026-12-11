#!/bin/sh
# Builds libreindexer.a (the builtin Reindexer engine) and the stub libs the Go binding links against.
# Usage: script/build-libreindexer.sh <reindexer-src-dir> <out-dir>
# The last stdout line is the CGO_LDFLAGS value to use for `go build -tags reindexer`.
set -eu
SRC=${1:?reindexer source dir (the Go module dir or a checkout)}
OUT=${2:?output dir}
mkdir -p "$OUT/build/include" "$OUT/stubs" # the engine includes "../_cmrc/..." through -I<build>/include
# The Go binding hardcodes these libs; the ones this build does not use become empty stub archives.
for l in rocksdb omp bz2 lz4 zstd; do
  if ! ls /usr/lib/*/lib$l.a /usr/lib/lib$l.a >/dev/null 2>&1; then
    printf '!<arch>\n' > "$OUT/stubs/lib$l.a"
  fi
done
LDFLAGS="-L$OUT/build -L$OUT/build/leveldb_lib-prefix/src/leveldb_lib-build -L$OUT/build/snappy_lib-prefix/src/snappy_lib-build -L$OUT/stubs"
cd "$OUT/build"
cmake "$SRC/cpp_src" -DCMAKE_BUILD_TYPE=Release -DBUILD_ANN_INDEXES=builtin \
  -DENABLE_ROCKSDB=OFF -DENABLE_TCMALLOC=OFF -DENABLE_JEMALLOC=OFF \
  -DENABLE_OPENSSL=OFF -DLINK_RESOURCES=OFF -DENABLE_LIBUNWIND=OFF -DWITH_CPPTRACE=OFF >&2
# generated headers first: the parallel build does not order them before the objects that include them
make -j"$(nproc)" friso_dict_resources >&2
make -j"$(nproc)" reindexer >&2
ls -la "$OUT/build/libreindexer.a" >&2
echo "CGO_LDFLAGS=\"$LDFLAGS\""
