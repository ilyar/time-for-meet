# syntax=docker/dockerfile:1
# tfm: static binary with builtin Reindexer (cgo + musl). Not yet built in CI: the dev machine had no Docker daemon.
ARG REINDEXER_VERSION=v5.19.0

FROM golang:1.24-alpine AS libreindexer
ARG REINDEXER_VERSION
RUN apk add --no-cache build-base cmake git linux-headers snappy-dev snappy-static leveldb-dev bzip2-static lz4-static zstd-static zlib-static
RUN git clone --depth 1 --branch ${REINDEXER_VERSION} https://github.com/restream/reindexer /src/reindexer
# Alpine's newer GCC raises warnings that upstream's -Werror turns into errors
RUN sed -i 's/ -Werror//' /src/reindexer/cpp_src/CMakeLists.txt
COPY script/build-libreindexer.sh /build-libreindexer.sh
# the slow layer (about 10 minutes): cached while REINDEXER_VERSION does not change
RUN /build-libreindexer.sh /src/reindexer /out | tail -1 | sed 's/^CGO_LDFLAGS=//' > /out/ldflags

FROM libreindexer AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 CGO_LDFLAGS="$(tr -d '"' < /out/ldflags)" \
    go build -tags reindexer -trimpath -ldflags '-linkmode external -extldflags "-static" -s -w' -o /tfm ./cmd/tfm \
 && mkdir /data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /zoneinfo.zip
ENV ZONEINFO=/zoneinfo.zip TFM_DB=builtin:///data/tfm TFM_ADDR=:8080
COPY --from=build /tfm /tfm
COPY --from=build --chown=10001:10001 /data /data
USER 10001:10001
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s CMD ["/tfm", "healthcheck"]
ENTRYPOINT ["/tfm"]
