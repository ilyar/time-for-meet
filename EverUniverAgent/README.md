# EverUniverAgent: a Telegram bot with pluggable features

## Purpose

The bot is the chat interface of the project, a feature is one capability that the bot offers to its users

The first feature is `/meet`: a group chooses a meeting time, the bot shows a poll card in the group, every participant marks the suitable time privately and the organizer publishes the link of the event

The scheduling logic and its storage live in time_for_meet_bot, this bot only talks to it, see [github.com/ever-guild/time_for_meet_bot](https://github.com/ever-guild/time_for_meet_bot)

## Summary

- the bot reaches time_for_meet_bot by private messages between the two bots (bot-to-bot), no shared network or secret is needed
- the participants mark time in an ephemeral message that only they see, or in the Mini App calendar that opens from the card
- the bot never asks for a time zone: the Mini App page reads it from the device and the bot remembers it
- texts follow the interface language of the Telegram profile: English by default and as the fallback, Russian and Ukrainian are translated
- the card in the group updates after the answers, the organizer sees the best times, picks one and replies to the card with the event link
- the final message carries the title, the time and the link, and an `.ics` file
- the organizer can cancel the meeting or restart the time picking for the same event

## Layout

| Path | Purpose |
|------|---------|
| `cmd/agent` | the executable, wires the parts together |
| `internal/app` | shell of the bot: routing of updates to features, `/help`, HTTP routes, background work |
| `internal/i18n` | language choice and locale catalogs, every component embeds its own `locales` folder |
| `internal/telegram` | Bot API client, update types, keyboards, ephemeral messages |
| `internal/features/meet` | the `/meet` feature |

## Adding a feature

A feature implements `app.Feature`: `Name`, `Help`, `Handle`, `Mount` and `Run`

1. create a package in `internal/features`
2. return `true` from `Handle` only for the updates that belong to the feature, the first feature that claims an update wins
3. keep no data in the agent: store per-poll text and per-user text in time_for_meet_bot through its meta and settings calls
4. add the feature to `Features` in `cmd/agent/main.go`

A callback of a feature needs a prefix that no other feature uses

## Configuration

| Variable | Purpose | Default |
|----------|---------|---------|
| `BOT_TOKEN` | token of this bot | required |
| `SERVICE_BOT_USERNAME` | username of the time_for_meet_bot bot | none |
| `SERVICE_BOT_ID` | Telegram id of that bot | none |
| `SERVICE_URL` and `SERVICE_SECRET` | HTTP address and bearer token, an alternative to the bot-to-bot link for local runs | none |
| `ADDR` | listen address of the HTTP routes | `:8081` |
| `APP_LINK` | direct link of the Mini App `https://t.me/<bot>/<app>`, required for `/meet` | none |
| `APP_ORIGIN` | origin of the page when it is hosted elsewhere, for CORS | none |

Both bots need Bot-to-Bot Communication Mode in BotFather

## State

The agent has no database. The group card of a poll (chat, message, thread, language, flags of the time picking) is stored as the opaque meta text of the poll in time_for_meet_bot, the saved time zone of a user as its settings text. After a restart the agent reads the cards of the open polls back from the service. Time picking screens that are not yet published live in memory only, an unfinished setup has to be opened again

## Languages

The language of a user comes from `language_code` in the Telegram profile, a code without a translation gets English

A message in a group is shared, so it uses the language of the organizer, the private screens of a participant and the Mini App use the language of that participant

Texts live in `locales/en.json`, `ru.json` and `uk.json` next to the code that uses them, English is the reference and a test compares the keys and the format verbs of the other files with it

To add a language, add it to `i18n.Langs` and put a file with all keys into every `locales` folder

## Creating a meeting

With `APP_LINK` set, `/meet Title` in a group answers with a button that opens the Mini App through a direct link, `https://t.me/<bot>/<app>?startapp=w_<id>`, the id binds the link to the chat and to the organizer, nobody else can use it

The wizard in the Mini App asks for the title, the duration, the days, the hours and the deadline, the time zone is read from the device, so the organizer is never asked for it

The bot posts the card of the poll in the group when the organizer publishes

Without `APP_LINK` the command answers that setting up meetings is not available, there is no wizard made of buttons

## Time zone

Nobody is asked for a time zone, the Mini App reads it from the device with `Intl` and stores it for the user

When `Intl` gives no zone or an unknown one, the page sends the offset from UTC in minutes (`getTimezoneOffset` with the sign reversed) and the bot stores a zone with that offset, `Etc/GMT` zones for whole hours and a fixed zone such as `Asia/Kolkata` for half hours

All times of a poll are minutes since the UTC epoch, the zone only changes how they are shown

A participant who has not opened the Mini App yet sees the time zone of the organizer in the private screen, labeled as such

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
```

While time_for_meet_bot lives in a sibling folder, `go.mod` has a `replace` line that points to it, remove the line after the module has a tagged release

The tests use `testkit` of time_for_meet_bot as the service and a fake Telegram

## Open questions

- the default of the service `reveal=organizer` hides the summary from participants
- tasks not done yet: events for subscribers, the widget in private chats, a Telegram webhook, a reminder and a hint to shift the time by an hour
