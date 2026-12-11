# time_for_meet_bot: a reusable service for picking a meeting time

## Purpose

The service owns the logic of choosing a time for a group: a poll with offered slots, the answers of the participants, ranking of the candidate times and the final decision of the organizer

Other programs use it through an HTTP API or through Telegram, where a client bot talks to this bot in private messages (bot-to-bot)

## Summary

- time is stored as minutes since the UTC epoch, a slot starts at a multiple of 15 minutes
- a poll has at most 168 slots and 64 participants
- a poll goes through `draft`, `open`, then `finalized` or `cancelled`
- the organizer sees who answered what, the other participants see only their own marks, the mode is set per poll with `reveal`
- candidates are ranked by `lex-v1`, the same order as in the first TypeScript version of the project, a shared fixture file guards the match
- every change of a poll raises `rev`, finalizing with a stale `expect_rev` fails with `rev_conflict`
- finalizing and creating a poll accept an `Idempotency-Key`, a repeat inside 24 hours returns the first result
- finished and old polls are removed after 30 days

## Layout

| Path | Purpose |
|------|---------|
| `api` | public wire types and `openapi.yaml`, the contract of the HTTP API |
| `client` | Go client for the API over HTTP or over the bot-to-bot link |
| `wire` | format of the bot-to-bot messages, shared by the client and the server |
| `testkit` | an in-memory instance for tests of programs that use the service |
| `cmd/time_for_meet_bot` | the executable |
| `internal/core` | candidate search, the algorithm without any input or output |
| `internal/service` | business rules and the `Store` interface |
| `internal/httpapi` | HTTP layer, authentication, rate limit |
| `internal/botlink` | Telegram side of the bot-to-bot link |
| `internal/store/memory` | store for tests and development |
| `internal/store/reindexdb` | store on the embedded Reindexer database |

## Client fields

A client keeps its own small state in the service so that it needs no database

- poll meta: `PUT /v1/polls/{id}/meta` stores opaque text of at most 2048 bytes, the organizer writes it, the poll revision does not change, the text comes back in every poll
- user settings: `GET` and `PUT /v1/users/me/settings` hold opaque text of at most 512 bytes per user, `DELETE /v1/users/me` removes them

The service never reads either text

## Configuration

| Variable | Purpose | Default |
|----------|---------|---------|
| `BOT_TOKEN` | token of this Telegram bot, enables the bot-to-bot link | none |
| `CLIENT_BOT_ID` | Telegram id of the only bot allowed to call the service, required with `BOT_TOKEN` | none |
| `SECRET` | bearer token of the HTTP API, optional when `BOT_TOKEN` is set | random |
| `ADDR` | listen address of the HTTP API | `:8080` |
| `DB` | Reindexer database | `builtin:///data/time_for_meet_bot` |

Both bots need Bot-to-Bot Communication Mode in BotFather, otherwise Telegram answers `USER_BOT_TO_BOT_DISABLED`

In bot mode the service ignores every sender except `CLIENT_BOT_ID`, and answers nobody else, so two bots can never start a loop

## Running

```sh
docker compose up -d
```

`compose.yml` expects the image tag in `IMAGE_TAG` and the values from the table above in `.env`, see `.env.example`

A build without `-tags reindexer` keeps data in memory and is meant for development only

## Bot-to-bot protocol

A request is a text message from the client bot to this bot, a reply goes back the same way

```text
TFM1Q <id> <n>/<total> <json>
TFM1R <id> <n>/<total> <json>
```

The request json has the fields `i` (id), `m` (method), `p` (path), `u` (acting user id), `k` (idempotency key) and `b` (body), the reply has `i`, `s` (status) and `b`

A long body is split into parts of at most 3500 characters, the receiver assembles them by id, a repeated request id is answered from a cache of 512 entries

The source of the format is [wire/wire.go](wire/wire.go)

## Using the service from Go

```go
c := client.New(client.NewBotTransport(serviceBotID, send))
poll, err := c.CreatePoll(ctx, userID, api.CreateInput{ /* ... */ })
```

`send` posts a text message to the service bot, the messages of the service bot go to `BotTransport.OnMessage`

Tests use `testkit.New()`, it serves the same API from memory

## Development

```sh
go vet ./...
go test -race ./...
go test -tags reindexer ./...
```

The tests with the `reindexer` tag need `libreindexer`, [script/build-libreindexer.sh](script/build-libreindexer.sh) builds it

`testdata/fixtures/candidates.json` holds the cases that the candidate search must reproduce, the file is generated outside this repository from the TypeScript implementation

## Open questions

- the default `reveal=organizer` hides the summary from participants, the product owner has not decided yet
- the events and outbox for subscribers of a poll are not implemented
