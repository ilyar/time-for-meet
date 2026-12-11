# syntax=docker/dockerfile:1
# agent: a static binary with the builtin Reindexer (cgo and musl)
# While time_for_meet_bot lives in a sibling folder (go.mod replace), the build context is the parent folder of both:
#   docker build -f EverUniverAgent/Dockerfile -t agent .
# After the split into two repositories drop the replace line in go.mod and use this repository as the context
ARG REINDEXER_VERSION=v5.19.0

FROM golang:1.24-alpine AS libreindexer
ARG REINDEXER_VERSION
RUN apk add --no-cache build-base cmake git linux-headers bzip2-static lz4-static zstd-static zlib-static
RUN git clone --depth 1 --branch ${REINDEXER_VERSION} https://github.com/restream/reindexer /src/reindexer
# Alpine's newer GCC raises warnings that upstream's -Werror turns into errors
RUN sed -i 's/ -Werror//' /src/reindexer/cpp_src/CMakeLists.txt
COPY EverUniverAgent/script/build-libreindexer.sh /build-libreindexer.sh
# the slow layer (about 10 minutes): cached while REINDEXER_VERSION does not change
RUN mkdir -p /out && /build-libreindexer.sh /src/reindexer /out | tail -1 | sed 's/^CGO_LDFLAGS=//' > /out/ldflags

FROM libreindexer AS build
WORKDIR /src
COPY time_for_meet_bot /src/time_for_meet_bot
COPY EverUniverAgent/go.mod EverUniverAgent/go.sum /src/EverUniverAgent/
WORKDIR /src/EverUniverAgent
RUN go mod download
COPY EverUniverAgent /src/EverUniverAgent
RUN CGO_ENABLED=1 CGO_LDFLAGS="$(tr -d '"' < /out/ldflags)" \
    go build -tags reindexer -trimpath -ldflags '-linkmode external -extldflags "-static" -s -w' -o /agent ./cmd/agent \
 && mkdir /data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /zoneinfo.zip
ENV ZONEINFO=/zoneinfo.zip DB=builtin:///data/agent ADDR=:8081
COPY --from=build /agent /agent
COPY --from=build --chown=10001:10001 /data /data
USER 10001:10001
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s CMD ["/agent", "healthcheck"]
ENTRYPOINT ["/agent"]
