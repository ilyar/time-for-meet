# syntax=docker/dockerfile:1
# agent: a static binary without cgo, it keeps no data (the state lives in time_for_meet_bot)
# While time_for_meet_bot lives in a sibling folder (go.mod replace), the build context is the parent folder of both:
#   docker build -f EverUniverAgent/Dockerfile -t agent .
# After the split into two repositories drop the replace line in go.mod and use this repository as the context
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY time_for_meet_bot /src/time_for_meet_bot
COPY EverUniverAgent/go.mod EverUniverAgent/go.sum /src/EverUniverAgent/
WORKDIR /src/EverUniverAgent
RUN go mod download
COPY EverUniverAgent /src/EverUniverAgent
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o /agent ./cmd/agent

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /zoneinfo.zip
ENV ZONEINFO=/zoneinfo.zip ADDR=:8081
COPY --from=build /agent /agent
USER 10001:10001
HEALTHCHECK --interval=30s --timeout=5s CMD ["/agent", "healthcheck"]
ENTRYPOINT ["/agent"]
