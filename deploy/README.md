# Deploying the bots to a VPS

Two containers run side by side: `tfm` (@time_for_meet_bot: core logic and storage) and `agent`
(@EverUniverAgent: the chat interface). They talk to each other through Telegram, bot-to-bot. Both bots talk to Telegram (outbound HTTPS only), so the server needs
**no open inbound ports, no domain and no TLS certificate** until the agent switches to webhooks.

## What to set

Both bots must have **Bot-to-Bot Communication Mode** enabled in @BotFather, otherwise Telegram answers
`USER_BOT_TO_BOT_DISABLED` and the two containers cannot talk.

| Where | Name | Value |
|-------|------|-------|
| `.env` | `TFM_BOT_TOKEN` | token of @time_for_meet_bot |
| `.env` | `AGENT_BOT_TOKEN` | token of @EverUniverAgent |
| `.env` | `TFM_BOT_ID`, `AGENT_BOT_ID` | numeric ids of the bots: the part of each token before the colon |
| `.env` | `TFM_BOT_USERNAME` | `time_for_meet_bot` (default) |
| `.env` | `IMAGE_TAG` | `claude-project-thread-46p0v3` (the development branch), a commit tag such as `sha-abc1234`, or `main` after the merge |
| GitHub | Packages visibility | images are private by default: make both packages public, or run `docker login ghcr.io` on the VPS with a personal access token that has `read:packages` |

tfm accepts requests only from the Telegram id in `AGENT_BOT_ID`; no shared secret is needed.
The optional HTTP API of tfm (`TFM_SECRET`, `TFM_ADDR`) is for tests and local runs.

Volumes (named, created by compose): `tfm-data` holds the tfm Reindexer database, `agent-data` the agent state.
Back them up by stopping the container and copying the volume.

## Steps

```sh
mkdir tfm && cd tfm
curl -O https://raw.githubusercontent.com/ilyar/time-for-meet/claude/project-thread-46p0v3/deploy/compose.yml
curl -o .env https://raw.githubusercontent.com/ilyar/time-for-meet/claude/project-thread-46p0v3/deploy/.env.example
# edit .env: TFM_BOT_TOKEN, AGENT_BOT_TOKEN, TFM_BOT_ID, AGENT_BOT_ID, IMAGE_TAG
docker login ghcr.io          # only if the packages are private
docker compose pull && docker compose up -d
docker compose ps             # both containers should become healthy
docker compose logs agent
```

Update: `docker compose pull && docker compose up -d`. Images are published by
`.github/workflows/images.yml` on every push to the development branch and `main`:
`ghcr.io/ilyar/time-for-meet/tfm` and `ghcr.io/ilyar/time-for-meet/agent`, tags: branch name, `sha-<short>`, `latest` (main only).

## Status

Not implemented yet: tfm events/outbox, the widget in private chats, Telegram webhook.

## Mini App calendar (optional)

The page is static (GitHub Pages, `/app/`), its API runs in the agent. Needs a domain `API_DOMAIN` pointing at the VPS, ports 80/443, then set `AGENT_APP_LINK` (`https://t.me/EverUniverAgent/<short name from BotFather /newapp>`), the repository variable `TFM_API_URL`, and run `docker compose --profile https up -d`.

Only one process may poll a bot token: stop any other copy of the bots (for example a test run) before starting these.
