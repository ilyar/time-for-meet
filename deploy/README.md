# Interim stack: running both bots from this repository

## Purpose

The folders `time_for_meet_bot` and `EverUniverAgent` are prepared to move into their own repositories, until then this folder runs both on one VPS

## Steps

Both bots need Bot-to-Bot Communication Mode in BotFather, the packages `time_for_meet_bot` and `agent` of this repository must be public or `docker login ghcr.io` must be done on the VPS with a token that has `read:packages`

```sh
mkdir stack && cd stack
B=https://raw.githubusercontent.com/ilyar/time-for-meet/claude/project-thread-46p0v3/deploy
curl -O $B/compose.yml
curl -o .env $B/.env.example
nano .env
docker compose pull && docker compose up -d
docker compose ps
docker compose logs -f
```

Set `IMAGE_TAG=claude-project-thread-46p0v3` in `.env` to run the development branch

Only one process may poll a bot token, stop any other copy of the bots before starting these

## Mini App

Set `API_DOMAIN`, `APP_LINK` and run `docker compose --profile https up -d`, details are in [EverUniverAgent/README.md](../EverUniverAgent/README.md)

## Open questions

- the images were built in CI, the first start on a real VPS is the real check
