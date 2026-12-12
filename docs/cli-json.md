# `omk --json`: the contract for apps

An application can drive `omk` instead of implementing the specification itself. With `--json`,
`omk` writes **one JSON object per line to stdout, and nothing else**. Every object has an `event`
field. Messages for people go nowhere else: stderr stays empty.

Within one major version of `omk`, events and fields are only added, never removed or renamed. An
app ignores events and fields it does not know. Messages (`message`) are for people and may change;
codes (`code`) do not.

## Commands

`check`, `info`, `verify`, `run`, `test`, `pull` and `list` accept `--json`. With `--json`, `run` never opens the chat in the terminal: it starts the engine and reports `ready`. Questions are never
asked in JSON mode: what would be a question is either a flag (`--yes`, `--unverified-engine`,
`--force`) or an `error` event the app can show to the user before calling
again with the flag.

## Events

| `event` | Fields | When |
|---|---|---|
| `step` | `message` | a stage begins ("Reading the manifest…") |
| `warning` | `message` | something the user should know; the command goes on |
| `file` | `file`, `size`, `state` (`have`, `found`, `copy`, `download`) | `pull`: where each file will come from |
| `progress` | `item` (a kit path, or a label), `done`, `total` (bytes; `total` may be 0 when unknown) | at most twice a second per item, and once at the end |
| `engine` | `origins`, `verified` | before an engine starts: where it comes from, and whether its files were confirmed with their publisher |
| `pulled` | `kit`, `dir` | `pull` finished |
| `ready` | `api`, `ui`, `port`, `platform`, `pid`, `log`, `model`, `request`, `context` | `run`: the engine answers. Send requests to `api` (OpenAI-compatible), with `model` when it is not empty, and merge `request` (the recipe's sampling and reasoning fields) into every request body |
| `exited` | `error` | `run`: the engine stopped on its own |
| `prompt` | `prompt`, `result` | `test`: one standard prompt measured |
| `result` | `data` | the command's result, always the last line on success |
| `error` | `code`, `message` | the command failed; always the last line on failure |

## Error codes

| `code` | Meaning | What an app can do |
|---|---|---|
| `kit_not_found` | no such kit folder, and not in the store | offer to pull it |
| `kit_ambiguous` | the short name matches several kits in the store | ask which one, then use the full name |
| `requirements_not_met` | the machine does not meet the kit's `requires` | explain; run again with `--force` (`run`, `test`) or `--yes` (`pull`) if the user insists |
| `disk_space` | not enough free space for the files to fetch | explain; free space or move the store |
| `engine_unverified` | the engine's files could not be confirmed with their publisher (offline, or the source no longer has them) | explain; run again with `--unverified-engine` only if the user accepts |
| `engine_altered` | an engine file differs from what its publisher published | do not offer to continue: the kit was altered |
| `engine_stopped` | the engine stopped on its own | show its log (`log` in `ready`) |
| `declined` | the user answered no to a question (terminal mode only) | — |
| `error` | anything else | show `message` |

## Exit status

`0` success, `1` failure (the `error` event says why), `130` stopped by the user (Ctrl-C).

## Example

```
$ omk run acme/My-Model-Q4_K_M --json
{"event":"step","message":"Checking the kit's files"}
{"event":"engine","origins":["github.com/ggml-org/llama.cpp"],"verified":true}
{"event":"step","message":"Starting llama.cpp b12977 (macos-arm64-metal)"}
{"api":"http://127.0.0.1:59985/v1","context":16384,"event":"ready","log":"…","model":"","pid":4242,"platform":"macos-arm64-metal","port":59985,"request":{"min_p":0,"temperature":1,"top_k":20,"top_p":0.95},"ui":"http://127.0.0.1:59985/"}
```
