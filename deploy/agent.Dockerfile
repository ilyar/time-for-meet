# syntax=docker/dockerfile:1
# agent: pure Go for now (no Reindexer yet), static, FROM scratch.
FROM golang:1.24-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o /agent ./cmd/agent && mkdir /data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /zoneinfo.zip
ENV ZONEINFO=/zoneinfo.zip AGENT_ADDR=:8081
COPY --from=build /agent /agent
COPY --from=build --chown=10001:10001 /data /data
USER 10001:10001
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s CMD ["/agent", "healthcheck"]
ENTRYPOINT ["/agent"]
