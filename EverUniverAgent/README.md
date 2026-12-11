# EverUniverAgent: a Telegram bot with pluggable features

## Purpose

The bot is the chat interface of the project, a feature is one capability that the bot offers to its users

The first feature is `/meet`: a group chooses a meeting time, the bot shows a poll card in the group, every participant marks the suitable time privately and the organizer publishes the link of the event

The scheduling logic and its storage live in time_for_meet_bot, this bot only talks to it, see [github.com/ever-guild/time_for_meet_bot](https://github.com/ever-guild/time_for_meet_bot)

## Summary

- the bot reaches time_for_meet_bot by private messages between the two bots (bot-to-bot), no shared network or secret is needed
- the participants mark time in an ephemeral message that only they see, or in the Mini App calendar that opens from the card
- the Mini App page is static and reads the time zone of the device, so the bot does not ask for a city
- the card in the group updates after the answers, the organizer sees the best times, picks one and replies to the card with the event link
- the final message carries the title, the time and the link, and an `.ics` file
- the organizer can cancel the meeting or restart the time picking for the same event

## Layout

| Path | Purpose |
|------|---------|
| `cmd/agent` | the executable, wires the parts together |
| `internal/app` | shell of the bot: routing of updates to features, `/help`, HTTP routes, background work |
| `internal/telegram` | Bot API client, update types, keyboards, ephemeral messages |
| `internal/features/meet` | the `/meet` feature |
| `internal/features/meet/storage` | databases of the feature behind the `meet.Persistence` interface |

## Adding a feature

A feature implements `app.Feature`: `Name`, `Help`, `Handle`, `Mount` and `Run`

1. create a package in `internal/features`
2. return `true` from `Handle` only for the updates that belong to the feature, the first feature that claims an update wins
3. keep the storage of the feature behind an interface in its own package and implement it in a `storage` subpackage
4. add the feature to `Features` in `cmd/agent/main.go`

A callback of a feature needs a prefix that no other feature uses

## Configuration

| Variable | Purpose | Default |
|----------|---------|---------|
| `BOT_TOKEN` | token of this bot | required |
| `SERVICE_BOT_USERNAME` | username of the time_for_meet_bot bot | none |
| `SERVICE_BOT_ID` | Telegram id of that bot | none |
| `SERVICE_URL` and `SERVICE_SECRET` | HTTP address and bearer token, an alternative to the bot-to-bot link for local runs | none |
| `DB` | Reindexer database of the state | `builtin:///data/agent` |
| `ADDR` | listen address of the HTTP routes | `:8081` |
| `APP_LINK` | direct link of the Mini App `https://t.me/<bot>/<app>`, empty hides the calendar button | none |
| `APP_ORIGIN` | origin of the page when it is hosted elsewhere, for CORS | none |

Both bots need Bot-to-Bot Communication Mode in BotFather

## Mini App

The page is [internal/features/meet/web/index.html](internal/features/meet/web/index.html), the API behind it is served by the bot under `/app/api`, every call is authorized by the signed `initData` of Telegram

Hosting options

- GitHub Pages: the workflow [pages.yml](.github/workflows/pages.yml) publishes the page, the repository variable `MEET_API_URL` holds the public HTTPS address of the bot, and `APP_ORIGIN` is the origin of the Pages site
- the bot itself: it serves the same page at `/app/` behind a reverse proxy with TLS

In BotFather run `/newapp`, choose the bot and give the address of the page, the short name becomes the part after the bot name in `APP_LINK`

The Mini App opens by a direct link, so it works in groups, but it has no access to the chat, the answers go through the API

## Running

```sh
docker compose up -d
```

Fill `.env` from `.env.example` first, `compose.yml` pulls the image of the bot, the service bot is deployed separately

## Development

```sh
go vet ./...
go test -race ./...
go test -tags reindexer ./...
```

While time_for_meet_bot lives in a sibling folder, `go.mod` has a `replace` line that points to it, remove the line after the module has a tagged release

The tests use `testkit` of time_for_meet_bot as the service and a fake Telegram

## Open questions

- the texts that users read are in Russian, the choice of the language is not made
- the default of the service `reveal=organizer` hides the summary from participants
- tasks not done yet: events for subscribers, the widget in private chats, a Telegram webhook, a reminder and a hint to shift the time by an hour
