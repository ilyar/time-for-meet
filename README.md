<h1 align="center">time-for-meet</h1>
<p align="center">Find a time that works for everyone</p>

## How it works

1. Alice creates an event with a name, a description and a meeting length range, then selects the times she is free on a seven-day time map with 15-minute rows: drag to select a range or type exact times in the 24-hour format, the event database lives in her `localStorage`
2. Bob opens the invitation link, enters a name, marks times as Yes or Maybe (the default is No), can add his own times and sends Alice a short reply link
3. Alice pastes the replies, several at once are fine: they are merged by name with the newer reply winning, candidates are recomputed on the 15-minute grid and she gets a compact link for the next participants with yes and maybe tallies per slot and the 5 best candidates, without names
4. After picking a candidate Alice shares a final link with an `.ics` download

All times are shown in the 24-hour format in the viewer's own time zone

## Development

```sh
bun install
bun run dev       # local development
bun run qa        # lint, test and build in sequence
```

## Link format

The data is encoded as TLB ([`src/schema/meet.tlb`](src/schema/meet.tlb)) → BoC → base64url

```sh
bun run gen:type  # meet.d.ts from meet.tlb
```

## Deploy

The [`.github/workflows/deploy.yml`](.github/workflows/deploy.yml) workflow builds and publishes the site on every push to `main`, in the repository settings set Pages source to GitHub Actions

The [`.github/workflows/pr.yml`](.github/workflows/pr.yml) workflow checks every pull request, both workflows run the same [`.github/actions/qa`](.github/actions/qa/action.yml) action with `bun run qa`, the Bun version comes from `packageManager` in `package.json`
