#!/bin/sh
# Builds libreindexer.a (the builtin Reindexer engine) and the stub libs the Go binding links against.
# Usage: script/build-libreindexer.sh <reindexer-src-dir> <out-dir>; then build with the printed CGO_LDFLAGS.
set -eu
SRC=${1:?reindexer source dir (the Go module dir or a checkout)}
OUT=${2:?output dir}
mkdir -p "$OUT/build" "$OUT/stubs"
mkdir -p "$OUT/build/include" # the engine includes "../_cmrc/..." through -I<build>/include, so the directory must exist
cd "$OUT/build"
cmake "$SRC/cpp_src" -DCMAKE_BUILD_TYPE=Release -DBUILD_ANN_INDEXES=builtin \
  -DENABLE_LEVELDB=ON -DENABLE_ROCKSDB=OFF -DENABLE_TCMALLOC=OFF -DENABLE_JEMALLOC=OFF \
  -DENABLE_OPENSSL=OFF -DLINK_RESOURCES=OFF -DENABLE_LIBUNWIND=OFF -DWITH_CPPTRACE=OFF
# generated headers first: the parallel build does not order them before the objects that include them
make -j"$(nproc)" friso_dict_resources
make -j"$(nproc)" reindexer
# the Go binding hardcodes these libs; the ones this build does not use are empty stubs
for l in rocksdb omp bz2 lz4 zstd; do
  ls /usr/lib/*/lib$l.a /usr/lib/lib$l.a >/dev/null 2>&1 || ar rcs "$OUT/stubs/lib$l.a"
done
echo "CGO_LDFLAGS=\"-L$OUT/build -L$OUT/build/leveldb_lib-prefix/src/leveldb_lib-build -L$OUT/build/snappy_lib-prefix/src/snappy_lib-build -L$OUT/stubs\""
