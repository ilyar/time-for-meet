# Deploying the bots to a VPS

Two containers run side by side: `tfm` (core and storage, never exposed to the internet) and `agent`
(EverUniverAgent). The agent talks to Telegram itself (outbound HTTPS only), so the server needs
**no open inbound ports, no domain and no TLS certificate** until the agent switches to webhooks.

## What to set

| Where | Name | Value |
|-------|------|-------|
| `.env` on the VPS | `TFM_SECRET` | any long random string, `openssl rand -hex 32`; shared by both containers |
| `.env` on the VPS | `AGENT_BOT_TOKEN` | the @EverUniverAgent token from BotFather |
| `.env` on the VPS | `IMAGE_TAG` | `claude-project-thread-46p0v3` (the development branch) or a commit tag such as `sha-abc1234`; `main` after the merge |
| GitHub, repository | Packages visibility | images are private by default: either make both packages public, or run `docker login ghcr.io` on the VPS with a personal access token that has `read:packages` |

The time_for_meet_bot token is **not** needed on the VPS: tfm does not talk to Telegram, only the agent does.
(In the dev sandbox `TIME_FOR_MEET_BOT_TELEGRAPH_API_KEY` exists for tests; leave it out of production.)

Volumes (named, created by compose): `tfm-data` holds the tfm Reindexer database at `/data`,
`agent-data` holds the agent database. Back them up by stopping the container and copying the volume.

## Steps

```sh
mkdir tfm && cd tfm
curl -O https://raw.githubusercontent.com/ilyar/time-for-meet/claude/project-thread-46p0v3/deploy/compose.yml
curl -o .env https://raw.githubusercontent.com/ilyar/time-for-meet/claude/project-thread-46p0v3/deploy/.env.example
# edit .env: TFM_SECRET, AGENT_BOT_TOKEN, IMAGE_TAG
docker login ghcr.io          # only if the packages are private
docker compose pull && docker compose up -d
docker compose ps             # both containers should become healthy
docker compose logs agent
```

Update: `docker compose pull && docker compose up -d`. Images are published by
`.github/workflows/images.yml` on every push to the development branch and `main`:
`ghcr.io/ilyar/time-for-meet/tfm` and `ghcr.io/ilyar/time-for-meet/agent`, tags: branch name, `sha-<short>`, `latest` (main only).

## Status

The agent image currently contains only the process skeleton (it checks the token and serves a health
endpoint); the chat scenario is not implemented yet.
