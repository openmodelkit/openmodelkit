# `omk --json` Contract Reference

With `--json`, `omk` writes one JSON object per line to stdout and nothing to stderr. Every line
has an `event` field. Ignore unknown events and fields.

## Commands supporting `--json`

`check`, `info`, `verify`, `run`, `test`, `pull`, `list`

In JSON mode, `omk` never prompts interactively. Use flags (`--yes`, `--force`,
`--unverified-engine`) when retrying after an actionable error event. `omk run --json` starts the
engine without opening a terminal chat and emits `ready`.

## Events

| `event` | Fields | Meaning |
|---|---|---|
| `step` | `message` | stage started |
| `warning` | `message` | non-fatal warning |
| `file` | `file`, `size`, `state` (`have`, `found`, `copy`, `download`) | file plan during `pull` |
| `progress` | `item`, `done`, `total` | byte progress (at most 2/sec per item) |
| `engine` | `origins`, `verified` | engine publisher origins and verification status before start |
| `pulled` | `kit`, `dir` | `pull` completed |
| `ready` | `api`, `ui`, `port`, `platform`, `pid`, `log`, `model`, `request`, `context` | engine is serving OpenAI-compatible API at `api`; merge `request` into every request body and set `model` if non-empty |
| `exited` | `error` | engine exited on its own during `run` |
| `prompt` | `prompt`, `result` | single standard test prompt finished during `test` |
| `result` | `data` | final command output on success |
| `error` | `code`, `message` | final line on failure |

## Error codes

| `code` | Meaning | Recommended action |
|---|---|---|
| `kit_not_found` | kit not found locally or in store | offer to pull it |
| `kit_ambiguous` | short name matches multiple installed kits | prompt user to disambiguate with full name |
| `requirements_not_met` | machine does not satisfy `requires` | explain; retry with `--force` (`run`, `test`) or `--yes` (`pull`) if user confirms |
| `disk_space` | insufficient free space | explain; free space or move store |
| `engine_unverified` | engine could not be verified against publisher | explain; retry with `--unverified-engine` only with explicit user consent |
| `engine_altered` | engine file hash differs from publisher | abort; do not offer to bypass |
| `engine_stopped` | engine exited unexpectedly | inspect `log` from `ready` |
| `declined` | user declined prompt (terminal mode only) | |
| `error` | general error | display `message` |

## Exit codes

- `0` success
- `1` failure (details in final `error` event)
- `130` interrupted (Ctrl-C)
