# Specification 0.1

This document defines the format of an Open Model Kit: what a kit contains, how its manifest is
written, how a kit is verified, run and tested, how kits are named, and where clients keep them.
Why the format exists and the principles behind it are in the [README](../README.md).

The key words **must**, **must not**, **should** and **may** are used as in RFC 2119.

## 1. A kit is a folder

A kit is a plain folder of files. It is not an archive.

```
Example-30B-A3B-Q4_K_M-exampleengine/
  omk.yaml                                       the manifest
  README.md                                      model card
  model/
    Example-30B-A3B-Q4_K_M-00001-of-00002.gguf
    Example-30B-A3B-Q4_K_M-00002-of-00002.gguf
    mmproj-BF16.gguf
    LICENSE
  engine/
    macos-arm64-metal/
      example-engine-1.4.0-macos-arm64.tar.gz    the official release asset, as published
```

- The manifest **must** be named `omk.yaml` and sit at the root of the kit.
- Every file of the kit except `omk.yaml` and `README.md` **must** be listed in the manifest with
  its SHA-256. A kit published on a git host may also hold, at its root only, the host's `.git`
  folder, `.gitattributes` and `.gitignore`; they are not part of the kit. A kit's folder on its
  author's machine may hold, at its root, a `.omk` folder where tools keep their own state (such as
  where the kit was published); it is not part of the kit and is never published.
- Paths are relative to the kit root, use `/`, and **must not** contain `..`.
- A kit **must not** contain symbolic links.

Because the manifest lists the SHA-256 of every file, a client can tell which files it already has
and fetch only the missing ones, and files that are identical across kits can be stored once.

The hashes also make the way a kit travels irrelevant. A kit may be downloaded, copied from a disk,
shared peer to peer or sent any other way: once its files are in a folder, the manifest proves them
intact (§3). §7 and §8 describe the common case, a kit fetched by name into a shared store; every
other way of moving a kit is equally valid.

## 2. The manifest

```yaml
omk: "0.1"
name: Example-30B-A3B-Q4_K_M-exampleengine
version: "1"                          # the kit's own version, raised when its files change

model:
  repo: acme/Example-30B-A3B          # the original model
  license: apache-2.0
  type: [text]                        # text, image, video, audio, embedding
  capabilities: [vision, tools, reasoning]
  openness: open-weights              # or open-source
  quantization:
    by: Example Labs
    repo: example-labs/Example-30B-A3B-GGUF
    variant: Q4_K_M
    revision: "<commit>"
  sources:                            # optional, links only
    paper: "<url>"
  load: file                          # file (default) or folder
  files:
    - file: model/Example-30B-A3B-Q4_K_M-00001-of-00002.gguf
      role: weights
      url: https://example.org/example-labs/Example-30B-A3B-GGUF/<commit>/Example-30B-A3B-Q4_K_M-00001-of-00002.gguf
      sha256: "<hash>"
      size: 19912345600
    - file: model/Example-30B-A3B-Q4_K_M-00002-of-00002.gguf
      role: weights-part
      url: "<url>"
      sha256: "<hash>"
      size: 2412345600
    - file: model/mmproj-BF16.gguf
      role: mmproj
      url: "<url>"
      sha256: "<hash>"
      size: 903456789
    - file: model/LICENSE
      role: license
      sha256: "<hash>"
      size: 11357

engine:
  name: example-engine
  kind: binary                        # binary or python
  release: https://example.org/example-engine/releases/v1.4.0
  compatible: ">=1.4.0"
  tested: "1.4.0"
  platforms:
    macos-arm64-metal:
      assets:
        - file: engine/macos-arm64-metal/example-engine-1.4.0-macos-arm64.tar.gz
          url: https://example.org/example-engine/releases/v1.4.0/example-engine-1.4.0-macos-arm64.tar.gz
          sha256: "<hash>"
          size: 38123456
  launch:
    command: ["{engine}/example-engine-1.4.0/example-server"]
    args:
      - ["--model", "{weights}"]
      - ["--projector", "{mmproj}"]
      - ["--host", "127.0.0.1", "--port", "{port}"]
      - ["--context", "{context}"]
      - "{recipe.args}"
    ready: { http: /health }
    api: /v1
    ui: /

requires:
  macos-arm64-metal:
    memory_gb: 32
    os: "14"

recipe:
  context: 16384
  args: ["--flash-attention"]
  sampling: { temperature: 1.0, top_p: 0.95, top_k: 20, min_p: 0 }
  reasoning:
    default: low
    levels:
      xhigh: { reasoning_effort: xhigh }
      high: { reasoning_effort: high }
      low: { reasoning_effort: low }
      none: { reasoning_effort: none }

tested_on:
  - platform: macos-arm64-metal
    machine: Apple M2 Pro, 32 GB
    os: macOS 26.2
    engine: "1.4.0"
    context: 16384
    results:
      short:  { prompt_tokens: 131, prompt_tps: 210.4, generated: 512, generation_tps: 29.1 }
      medium: { prompt_tokens: 4102, prompt_tps: 480.2, generated: 512, generation_tps: 27.8 }
      long:   { prompt_tokens: 14935, prompt_tps: 402.7, generated: 512, generation_tps: 25.0 }
    peak_memory_gb: 22.4
    date: "2026-12-12"
    tested_by: "<name>"
    fingerprint: "<hash>"

credits:
  model: Acme
  quantization: Example Labs
  engine: Example Engine authors
  kit: "<kit author>"
  attribution: "<the sentence the model's authors ask to show, if any>"
```

The numbers above are illustrative.

### 2.1 Writing the manifest

- The manifest is **YAML 1.2**. It is valid when it passes the JSON Schema published with this
  specification ([`schema/omk-0.1.schema.json`](../schema/omk-0.1.schema.json)).
- Values that could be read as another type **must** be quoted: versions (`omk: "0.1"`), revisions,
  hashes.
- Clients **must** ignore fields they do not recognize, and platforms whose names they do not know
  (§2.4), so a kit can carry more than an older client reads. The vocabularies of `kind`, `load`
  and `role` are closed in this version: a new value comes with a new version of the format, and a
  client refuses a manifest whose `omk` is a version it does not implement, saying so.

### 2.2 Model

`repo`, `license` and `quantization` say where the weights come from and under which terms;
`quantization.revision` pins exactly which files were used. `openness` is `open-weights` or
`open-source` (weights plus training data and code); a kit never carries training data, and
`sources` **may** link to it.

`type` lists what the model produces: one or more of `text`, `image`, `video`, `audio`, `embedding`.
`capabilities` uses a small vocabulary (`vision`, `video`, `audio`, `tools`, `reasoning`) for what it
accepts or can do.

`files` lists every model file with its `role`:

| Role | Meaning |
|---|---|
| `weights` | the weights file the engine is pointed at (the first part when split) |
| `weights-part` | further parts of split weights |
| `mmproj` | vision or audio projector |
| `draft` | a draft model or prediction head for speculative decoding |
| `config`, `tokenizer` | configuration and tokenizer files of a model folder |
| `license`, `notice` | the model's license and notice files |
| `other` | anything else the engine needs |

`load` says how the engine opens the model: `file` (the `weights` file) or `folder` (the `model/`
folder, as safetensors engines load it).

`url` is where the file was published, at the pinned revision. It records provenance and serves
authenticity checks and fetching; nothing needs it to run. `size` is in bytes; a client stops a
download that goes beyond it.

The model's license file, and its notice file where there is one, **must** be included when the
license requires them in copies.

**Model files are data.** Code comes only from the engine (§4), so a model file **must not** be
in a format whose loading can run code, and the model folder **must not** carry code:

- accepted, among others: GGUF, safetensors, ONNX, Core ML, OpenVINO IR,
  and the plain JSON and text files of tokenizers and configurations;
- refused: Python pickle, which checkpoints in `.bin`, `.pt`, `.pth` and `.ckpt` files contain;
  archives holding a pickle; NumPy arrays of Python objects; Python source (the "remote code" of
  some model repositories); native libraries and executables.

A client **must** refuse a kit whose model files break this rule, judging each file by its content,
not only by its name: a pickle renamed `.gguf` is still a pickle. The check accepts what it
recognizes rather than refusing what it knows to be dangerous, so a format nobody thought of is
refused, not let through:

1. A file is refused when its content shows code: a pickle header (`0x80` then the protocol,
   2 to 5) or the shape of a protocol 0 or 1 pickle (it ends with `.` and calls `GLOBAL` or opens
   with a mark); a zip archive anywhere in the file (its end-of-directory record, which readers find
   even with bytes in front); an executable or library (ELF, Mach-O, PE); a script (`#!`); a NumPy
   array whose dtype is an object.
2. Otherwise it is accepted when its content is a known data format: GGUF (`GGUF` magic),
   safetensors (an 8-byte little-endian header length, then `{`), a NumPy array, ONNX (an `.onnx`
   file starting with the protobuf field `ir_version`), or text (UTF-8, no NUL).
3. Otherwise it is accepted as raw tensor data only under an extension of raw data: `.bin`, `.data`,
   `.onnx_data`, `.weight`, `.weights`, `.model`, `.tiktoken`, `.mlmodel`, `.pb`, `.mil`, `.experts`,
   `.pack`.
4. Anything else is refused. The list grows when a real format needs it.

A model file's name **must not** end in an extension of code or pickle either (`.py`, `.so`,
`.dylib`, `.dll`, `.exe`, `.pt`, `.pth`, `.ckpt`, `.pkl`, …), and the kit folder **must not** hold
files the manifest does not list (§1): an engine that loads a folder would load them, unverified.

### 2.3 Engine

`tested` is the build the measurements come from. `compatible` is informational, for people: the
builds the author expects to work, such as `">=1.4.0"`. A client does not act on it, since a kit
carries exactly one build.

**The engine is carried as its official release assets, exactly as published** (§4). Each platform
lists its `assets` with `file`, `url`, `sha256` and `size`.

`kind` says how a client prepares the engine:

- **`binary`**: every asset is an archive (`.tar.gz`, `.tgz`, `.tar`, `.zip`). They are unpacked,
  in order, into one folder: `{engine}`. A client **must** refuse an archive whose entries, or the
  targets of its links, lie outside that folder, and an entry whose path goes through a link already
  on disk (one archive could plant a link that the next one writes through). An archive may expand
  to at most 50 times its size, or 16 GiB if that is more.
- **`python`**: one asset is a Python interpreter build with `role: python` (an `install_only` archive
  of [python-build-standalone](https://github.com/astral-sh/python-build-standalone)), and every other
  asset is a wheel (`.whl`, `role: wheel` or no role), each with the `url` it was published at
  (PyPI or another index). The wheels **must** be the complete set the engine needs on that
  platform. A client unpacks the
  interpreter (its `python/bin/python3`, or `python/python.exe` on Windows), creates an environment
  with that interpreter's `venv`, and installs exactly those wheels with no index and no dependency
  resolution, with the user's own Python settings (`PYTHONPATH`, user site packages) kept out. The
  environment's interpreter is `{python}`. Nothing is fetched at install time.

A platform **may** also set `command`, replacing `launch.command` there (release archives lay their
files out differently on each OS), and `env`, adding environment variables; where both set a
variable, the platform's value wins. On Windows a client adds `.exe` to the program when the
manifest names it without. The engine runs with the kit root as its working directory.

`launch` says how to start the engine:

- `command`: the program and its fixed first arguments. It **must** be the engine the kit carries:
  for `binary`, a file inside `{engine}` (`{engine}/<path>`, with no `..`) that is a server program,
  not an interpreter (`python`, `node`, `sh`, `bash`, `cmd`, `powershell`, `perl`, `ruby`, …); for
  `python`, exactly `["{python}", "-m", "<module>"]`, where `<module>` is a module found in the
  kit's wheels and is not an installer (`pip`, `setuptools`, …). A client **must** refuse any other
  command: a manifest cannot start a program that is not its engine.
- `args`: a list of strings and groups. A **group** (a list) is dropped whole when one of its
  placeholders has no value, so `["--mmproj", "{mmproj}"]` disappears for a model without a
  projector. A string that is exactly `"{recipe.args}"` is replaced by the recipe's arguments.
- `env`: environment variables, optional. Only settings are allowed, never paths: a value **must
  not** contain `/`, `\` or a placeholder, and the name **must** be one of `HF_HUB_OFFLINE`,
  `TRANSFORMERS_OFFLINE`, `HF_DATASETS_OFFLINE`, `TOKENIZERS_PARALLELISM`, `CUDA_VISIBLE_DEVICES`,
  `CUDA_DEVICE_ORDER`, `CUDA_MODULE_LOADING`, `HIP_VISIBLE_DEVICES`, `ROCR_VISIBLE_DEVICES`,
  `GPU_DEVICE_ORDINAL`, `ONEAPI_DEVICE_SELECTOR`, `ZE_AFFINITY_MASK`, `PYTHONUNBUFFERED`,
  `PYTHONIOENCODING`, `PYTHONUTF8`, `PYTORCH_ENABLE_MPS_FALLBACK`, or begin with `GGML_`, `LLAMA_`,
  `MLX_`, `OMP_`, `MKL_`, `OPENBLAS_`, `VECLIB_`, `BLIS_` or `HF_HUB_`. The list says what is
  allowed rather than what is forbidden, because the variables that load code into a process
  (`LD_PRELOAD`, `DYLD_*`, `PYTHONPATH`, `CUDA_INJECTION64_PATH`, `VK_ICD_FILENAMES`, …) are many and
  differ per runtime and driver. It grows when a kit needs a setting that loads nothing.
- `ready`: how to know the engine is ready; `http: <path>` means a `GET` on that path answers `200`.
- `api`: the base path of the OpenAI-compatible API.
- `ui`: optional, the path of the engine's own web page.
- `model`: optional, the model name to send in requests, for engines that require one.

Placeholders are filled in `command` and `args`; `recipe.args` and `env` are taken as written. A
placeholder this version does not define is an error. A placeholder with no value (a model with no
projector, for `{mmproj}`) drops the group that holds it, and is an error outside a group.

| Placeholder | Value |
|---|---|
| `{engine}` | the folder where the binary assets were unpacked |
| `{python}` | the environment's Python interpreter (python kind) |
| `{kit}` | the kit root |
| `{weights}` | the `weights` file, or the folder holding it when `load: folder` |
| `{mmproj}`, `{draft}` | the file with that role, if any |
| `{port}` | a free local port chosen by the client |
| `{context}` | `recipe.context` |
| `{sampling.<name>}` | a value of `recipe.sampling` |

The engine **must** listen on `127.0.0.1` unless the user asks otherwise. A manifest **must not**
pass an address that opens it to the network (`0.0.0.0`, `::`), and a client **should** check,
once the engine is ready, that it does not answer on the machine's network addresses, and stop it
if it does.

### 2.4 Platforms

A platform is `<os>-<arch>-<backend>`:

- `os`: `macos`, `linux`, `windows`
- `arch`: `arm64`, `x64`
- `backend`: `metal`, `mlx`, `cpu`, `cuda12`, `cuda13`, `vulkan`, `rocm`, `sycl`

For example `macos-arm64-metal`, `linux-x64-cuda12`, `windows-x64-vulkan`. A kit has at least one
platform, and adds more as they are tested. Clients ignore platforms they do not know.

### 2.5 Requirements and evidence

`requires` is the minimum the kit author declares, per platform:

- `memory_gb`: system or unified memory, and `vram_gb`: dedicated GPU memory, in GiB. A client
  allows 2% less, since machines report a little less than their label.
- `os`: the minimum version of macOS (`"14"`) or Windows (`"10"`, `"11"`; Windows 11 is the
  version 10 builds from 22000 on). On Linux it is not compared in this version: the version of
  one distribution says nothing about another.
- `driver`: `"cuda >= <version>"`, the CUDA version the NVIDIA driver supports. Other drivers are
  not checked in this version.

`tested_on` is the evidence: the machines where the kit was run, and what it did there (§5). They
are not the same thing: a kit can declare "any Apple Silicon with 32 GB" after testing on one M2
Pro. Each new test adds a line.

Both are machine-readable, so whoever lists kits can filter them by a user's machine and show only
the ones that fit. The model card **should** repeat the requirements on its first line, for people
browsing by hand: *Runs on: Apple Silicon · 32 GB+ · macOS 14+*.

### 2.6 Recipe

`context` is the context size the kit is run and tested with. For a model whose `type` includes
`text`, it is required and **must** be at least 16,384 tokens: a model that only runs with a shorter
context does not run in practice, and does not make a kit. Other types may leave it out.

`args` are extra launch arguments, placed where `launch.args` says `"{recipe.args}"`.

`sampling` holds the sampling values. They are sent in every request body under their own names
(`temperature`, `top_p`, `top_k`, `min_p`, `presence_penalty`, `repeat_penalty`, …); an engine that
does not know a field ignores it. A kit **may** also pass them as launch arguments through
`{sampling.<name>}`.

`reasoning` lists the reasoning levels the model supports and the default one. Each level is the
object merged into the request body to select it, written as the engine and the model's template
actually accept it.

### 2.7 Credits

`credits` names who did what: the model's authors (`model`), the quantizer (`quantization`, when
someone quantized it), the engine's authors (`engine`), and the kit's author (`kit`), who wrote the
recipe and took the measurements. `model`, `engine` and `kit` are required. Nobody appears as the
author of work that isn't theirs.

`attribution` is optional. It holds the sentence the authors of the model ask to be shown wherever
it is redistributed, word for word, such as a line the model's license requires or the line a
`NOTICE` file asks for. A client that presents a kit to people, in a model card or an application, **should** show it.

The publisher of a kit is responsible for having the right to redistribute its files and for
meeting their licenses. Checks made by a client are aids and do not establish that a kit complies.

## 3. Verifying a kit

Verification has two steps, and they prove different things.

1. **Integrity.** Every listed file is present and matches its SHA-256. This proves the kit is
   intact. It does not prove the kit is genuine: a forged kit can carry forged files with matching
   hashes.
2. **Authenticity.** Each file is checked against its `url`. This proves the file is the one that
   URL publishes. Whether that publisher is the right one is for the user to judge, as with any
   download: a client names the engine's origin when it starts it (below).

How a client learns the hash published at a URL, in order:

- a host that shows the SHA-256 of its files: Hugging Face (the `X-Linked-Etag` header of the
  file's `resolve` URL, read without following the redirect), a GitHub release (the `digest` of the
  asset in the release API), PyPI (the `digests.sha256` of the file in the project's JSON API);
- on any other host, a file next to it at `<url>.sha256`, whose first word is the SHA-256 (the
  format `sha256sum` writes): any host can publish one;
- otherwise, the file itself, downloaded from the URL and hashed, if it is small enough to be worth
  it (`omk` does this up to 512 MiB).

Integrity can always be checked from the kit alone, with nothing online. Authenticity needs the
source, once; a client **should** remember the result.

A file fails authenticity when its source shows a different hash: the file is not what that source
publishes. When the source answers that it has no such file (`404`, `410`), the file is **not
found**: it may have been removed since, and the kit's own hashes still hold, but nobody can confirm
it any more. A source that cannot be reached (no network, a rate limit, a server error) leaves the
file unchecked. Neither is a failure of the kit; both mean the publisher cannot confirm it now.

**Before an engine runs.** A client **must** check the authenticity of the platform's engine assets
when it can reach their source, and **must not** start an engine that fails it. It names where the
engine comes from (`github.com/<owner>/<repo>` for a GitHub release, `huggingface.co/<org>/<repo>`,
`pypi.org/project/<name>` for a wheel on PyPI, the host name for anything else), without asking:
people run a kit because someone they know pointed them to it, and that choice is where trust in a
publisher lies (§10.2).

An engine starts only once its files have been confirmed with their publisher, now or on an earlier
run; the result is remembered, so a verified kit runs offline from then on. Otherwise a kit could
name a known publisher in its `url`, carry other bytes, and go unchecked whenever the network is
down. A user on a machine that is never online may choose to run an unverified engine, explicitly,
each time; so may a user whose kit outlived the place its engine was published (not found, above).

## 4. The engine is upstream's

- Engine assets **must** be the official release files, byte for byte, as their authors publish
  them. The `url` of each asset points to that publication.
- Kits **must not** modify, rebuild or re-sign an engine. The engine stays attributable to the people
  who wrote it.
- The engine's license travels inside its release assets.

## 5. How a kit is tested

A test runs the kit on one machine and produces one result: a line of `tested_on`. Results from
different machines can be compared only if they were measured the same way, so the procedure is
part of the format.

### 5.1 The procedure

1. Read the machine: CPU or chip, memory, operating system, GPU.
2. Verify the kit (§3, integrity at least).
3. For each of the three standard prompts, in order:
   1. start the engine with the recipe, at `recipe.context` and the default reasoning level;
   2. send one warm-up request (`"Hi"`, 1 output token), not measured;
   3. send the prompt, streamed, with `max_tokens: 512` and the recipe's sampling;
   4. stop the engine.

   | Prompt | Length | What it shows |
   |---|---|---|
   | `short` | about 130 tokens | a quick question |
   | `medium` | about 4,100 tokens | a working document |
   | `long` | about 14,200 tokens | the 16,384 context, nearly full |

   Token counts vary with the tokenizer. The `long` prompt leaves room for the
   512 output tokens with any tokenizer up to about 10% less efficient.

4. For each prompt record the prompt tokens, the tokens generated, the prompt processing speed and
   the generation speed (§5.2). Record the peak memory used by the engine over the whole test.

Restarting the engine for each prompt guarantees an empty cache on any engine. The three prompts
are published with this specification as plain text files ([`spec/test/`](test/)); a test **must**
use them. The procedure covers models whose `type` includes `text`; tests for the other types come
in a later version.

### 5.2 Measures

All timings are taken by the client, over the streamed API, so they mean the same on every engine.

- **`prompt_tps`**: prompt tokens ÷ time from sending the request to the first streamed token.
- **`generation_tps`**: (generated tokens − 1) ÷ time from the first to the last streamed token.
- Token counts come from the response's `usage`, which the client asks for with
  `stream_options: {"include_usage": true}`. An engine that does not send it cannot be tested:
  counting streamed chunks would not give comparable numbers, since a chunk may hold several
  tokens.
- Requests go to `<launch.api>/chat/completions`, with the prompt as one user message, `stream:
  true`, `max_tokens: 512`, the recipe's sampling, and the default reasoning level's fields merged
  last (they win over sampling fields of the same name).
- A prompt result is valid only if at least 128 tokens were generated.
- **`peak_memory_gb`**: the highest memory the engine's process tree used in RAM, weights included
  whether mapped from their file or copied. On Apple Silicon the GPU shares that memory, and macOS
  counts mapped files only in the resident set and private GPU memory only in the physical
  footprint, so a client takes the larger of the two. **`peak_vram_gb`**: the highest dedicated
  GPU memory used, when the platform has a discrete GPU.

### 5.3 The result

A result has the fields of a `tested_on` line: `platform`, `machine`, `os`, `engine` (the build
used), `context`, `results` (`short`, `medium`, `long`), `peak_memory_gb`, `peak_vram_gb` where
measured, `date`, and:

- **`machine`**: the machine, written so that the same machine always gives the same text: the CPU
  or chip as the system names it, then the memory in GiB rounded to the nearest whole number, then
  each dedicated GPU with its memory, separated by `, `. For example `Apple M2 Pro, 32 GB` or
  `AMD Ryzen 9 7950X, 64 GB, NVIDIA GeForce RTX 4090 24 GB`. Clients compare machines by this text.

- **`tested_by`**: who ran the test. A result without a name is not accepted into a kit.
- **`fingerprint`**: the SHA-256 of these lines, joined with `\n` and with no newline at the end:
  first `<sha256>  <file>` for each model file and each engine asset of the tested platform, sorted
  by file; then `recipe  <sha256>`, where the hash is of the canonical JSON (RFC 8785) of an object
  with the keys `recipe`, `launch` (the manifest's `engine.launch`), `command` and `env` (the tested
  platform's, or `null`), each taken from the manifest as written, without adding or dropping
  fields. It proves the result was measured on the same parts, run the same way: changing a file,
  the recipe or the launch makes earlier results stop matching. Worked examples are in
  [`spec/conformance/`](conformance/).

### 5.4 Results enter a kit by acceptance

Anyone may test a kit and propose the result. The kit's maintainer decides whether it enters
`tested_on`. A result **must** be rejected when:

1. it does not follow the procedure or does not validate against the schema;
2. its `fingerprint` does not match the kit;
3. it adds nothing: the same platform and machine are already listed with the same engine build.

Otherwise the maintainer judges whether the numbers are plausible. Accepting a result means the
maintainer answers for it; `tested_by` says who measured it.

A kit records the results its maintainer accepted. Results may also be collected elsewhere, by
anyone; where and how is outside this specification.

## 6. Running a kit

Everything in a kit can be run by hand: unpack the engine assets (or create the Python
environment), then start `launch.command` with `launch.args` filled in. A client **may** do it for
the user: check the machine against `requires`, verify the files, prepare the engine, start it, and
expose its OpenAI-compatible API. A client is installed separately and is never bundled inside a
kit.

When a kit has several platforms, a client chooses, among those whose `os` and `arch` match the
machine and whose backend the machine supports, the first in this order: `cuda13`, `cuda12`,
`rocm`, `vulkan`, `sycl`, `metal`, `mlx`, `cpu`. The user may name another.

## 7. Names

People get kits by name. A kit name has the form

```
[host/]org/kit[:version]
```

- **`host`** is where the kit is published. Without it, the host is `huggingface.co`. The first
  part of a name is a host when it contains a `.` or a `:`, or is `localhost`.
- **`org`** is the publisher: the account or organization on that host.
- **`kit`** is the kit, usually its manifest `name` followed by `-OMK`.
- **`version`** is optional. Without it, a client takes the latest. `:2` and `:v2` name the same
  version.

`org`, `kit` and `version` start with a letter or a digit and hold only letters, digits, `.`, `_`
and `-`, with no `..`.

Examples: `acme/Example-30B-A3B-Q4_K_M-exampleengine-OMK`,
`acme/Example-30B-A3B-Q4_K_M-exampleengine-OMK:2`, `example.org/team/my-kit-OMK`.

A kit's name **should** end in `-OMK`, the way names on model hosts already end in the format of
their files: whoever browses a host sees a package ready to run, not bare weights, and a search for
`OMK` finds every kit. Where a host's pages carry tags, a kit
**should** also carry the tag `omk`. Neither makes a folder a kit: only a valid `omk.yaml` does
(§2), and a client **must not** take a folder for a kit because of its name.

Before `-OMK`, a kit's name **should** carry its engine, written as its authors name it, in lower
case, with no dots or hyphens (`exampleengine` for Example Engine, `fastlm` for fast-lm, `acmecpp`
for acme.cpp). The same weights can run on more than one engine, and an engine runs only on
some machines, so whoever browses a host tells the kits apart before downloading. A manifest `name`
usually ends the same way, as in `Example-30B-A3B-Q4_K_M-exampleengine`. The engine in a name is a label
for people, like the rest of the name. A client **must not** rely on it, and shows where the engine
really comes from (§3).

Two different kits can never have the same name: a host gives each `org` to one owner, and the
host is part of the name. Nobody assigns names. Names are compared without regard to case.

A name says who published a kit, not that the kit is good: verification (§3) says whether its
parts are what their authors published.

### 7.1 Where a name points

A kit is published as its folder (§1), served as plain files over HTTPS. Any host can serve kits:
no software runs on the server, so a web server, an object store or a CDN all work.

On any host, the files of a kit are at

```
https://<host>/<org>/<kit>/<version>/<file>
```

where `<version>` is `v<version>` for a name with `:version`, and `latest` for a name without
it. `latest` holds the newest version, as a copy or as a redirect to its folder. File paths are
percent-encoded in URLs, one path segment at a time. Only `localhost`, `127.0.0.1` and `::1`,
compared whole, are reached over `http`.

For example, the kit `example.org/acme/my-kit` in its version 1 and as the latest:

```
https://example.org/acme/my-kit/v1/omk.yaml
https://example.org/acme/my-kit/v1/model/my-model-Q4_K_M.gguf
https://example.org/acme/my-kit/v1/engine/...
https://example.org/acme/my-kit/latest/omk.yaml
```

A publisher raises the kit's `version` when its files or its recipe change, and publishes the new
version in a new folder; a published version folder is never changed.

A publisher **may** publish only `omk.yaml` (and `README.md`), without the files: a client then
fetches each file from its `url`, and the hashes decide as always. The kit a client ends up with is
complete all the same (§1); only the host is lighter.

### 7.2 The default host

A name without a host points to `huggingface.co`, so that the most common case is also the
shortest name. It is a convenience: a kit there is published the same way, as its folder in a
repository, and gets no other treatment. Hugging Face decides the form of its own addresses:

```
https://huggingface.co/<org>/<kit>/resolve/<revision>/<file>
```

where `<revision>` is the repository tag `v<version>` for a name with `:version`, and `main`
without it.

## 8. The store

A client keeps kits in a **store**. When every client uses the same store, in the same place, a
file fetched by one is there for all of them, and nothing is downloaded twice.

### 8.1 Where it is

| System | Store |
|---|---|
| macOS | `~/Library/Application Support/OpenModelKit` |
| Linux | `$XDG_DATA_HOME/omk`, by default `~/.local/share/omk` |
| Windows | `%LOCALAPPDATA%\OpenModelKit` |

A user may keep the store elsewhere, for example on a second internal disk or an external one.
The choice is written in a configuration file that stays on the system disk, so every client finds
it:

| System | Configuration file |
|---|---|
| macOS | `~/Library/Application Support/OpenModelKit/config.json` |
| Linux | `$XDG_CONFIG_HOME/omk/config.json`, by default `~/.config/omk/config.json` |
| Windows | `%APPDATA%\OpenModelKit\config.json` |

```json
{ "store": "/Volumes/Models/OpenModelKit" }
```

A client finds the store in this order: the environment variable `OMK_HOME`; the `store` in the
configuration file; the place in the first table. Unknown keys in the configuration file are
ignored and kept.

A chosen store (from `OMK_HOME` or the configuration file) that is not there is created only when
the folder that would hold it exists. When that folder is missing too, a client **must not** create
anything: the disk is almost always not connected, and creating the path would put the store on the
system disk instead. It stops and says so.

A store on a filesystem without hard links (FAT, exFAT) works, but every kit file is then a copy
of its blob and takes twice the space. A client should warn when the store is chosen there.

### 8.2 What it holds

```
<store>/
  blobs/sha256/<sha256>        every file, once, named by its SHA-256
  kits/<host>/<org>/<kit>/     a kit: its manifest, model card, and its files as links to blobs
  engines/<key>/               binary engines, unpacked
  pythons/<key>/               Python interpreters, unpacked
  envs/<key>/                  Python environments
  locks/                       one empty lock file per blob or folder being written
  cache/                       a client's own caches (hashes, authenticity)
  logs/                        engine logs
```

- **Blobs** are the files themselves. A file used by ten kits is stored once.
- **Kits** are folders laid out exactly as §1 describes; their files are hard links to the blobs (a
  copy where the filesystem cannot link). `<host>`, `<org>` and `<kit>` are in lower case, and a
  `:` in the host becomes `_`. A kit fetched from a URL goes under `kits/url/<host>/<path>`, in
  lower case; one from a local folder under `kits/local/<name>`. The store holds one version of
  each kit: pulling another version replaces the folder's files, and files the new manifest does not
  list are removed.
- A client **should** keep the folders of a kit read-only once the kit is complete, and open them
  only for its own changes (another version, a manifest it rewrites, removing the kit). An engine
  that keeps a cache beside the files it reads would otherwise add a file the manifest does not list,
  and the kit would fail its next check (§1). Only the folders: the files are links to blobs, shared
  with other kits and sometimes with other tools. Where the system lets programs write into a
  read-only folder, this protection is absent.
- **Engines, interpreters and environments** are what a client prepared from a kit's assets
  (§2.3). A key is the first 24 hex digits of the SHA-256 of some hashes, each followed by `\n`:
  for `engines/`, the platform's assets in manifest order; for `pythons/`, the interpreter alone (its
  key is its own hash, first 24 digits); for `envs/`, the interpreter, then the wheels sorted. The
  same assets give the same folder for every client. A client may delete them when no engine is
  running from them: they are rebuilt from the blobs.

### 8.3 Writing to it

Several clients may use the store at once:

- Before writing `<blob>.part`, or preparing an engine, interpreter or environment, a client takes
  an exclusive lock (`flock`, `LockFileEx`) on `locks/<sha256>.lock`, `locks/engine-<key>.lock`,
  `locks/python-<key>.lock` or `locks/env-<key>.lock`, waits while another client holds it, and
  checks again afterwards whether the work is already done.
- A file is written to `<blob>.part`, hashed, and renamed to `<blob>` only when its SHA-256
  matches. A blob that exists is complete and correct, and is never modified.
- A partial `<blob>.part` may be resumed by any client, under the lock.
- An unpacked engine, interpreter or environment is complete only when it contains the file
  `.omk-complete`; a folder without it is rebuilt.
- While a kit is being pulled, its manifest sits in its folder as `.omk-pending.yaml`, and becomes
  `omk.yaml` at the end. A client removes a blob only when no `omk.yaml` and no `.omk-pending.yaml`
  in the store lists it.
- Files the client keeps for itself (caches, configuration) are written to a temporary file and
  renamed, never in place.

### 8.4 Files other tools already have

Before downloading a file, a client **should** look for it, by its SHA-256, where other tools keep
model files by hash:

| Tool | Location |
|---|---|
| Hugging Face | `<hub>/models--*/blobs/<sha256>`, where `<hub>` is `$HF_HUB_CACHE`, `$HF_HOME/hub`, or `~/.cache/huggingface/hub` |
| Ollama | `<models>/blobs/sha256-<sha256>`, where `<models>` is `$OLLAMA_MODELS` or `~/.ollama/models` |

A file found there is brought into the store as a clone where the filesystem supports it (no extra
space), else a hard link, else a copy, and is hashed before it is kept. A client **must not**
modify, move or delete another tool's files.

## 9. Implementing a client

Everything a client needs is in this document. A minimal client that runs kits:

1. **Resolve** a name to its host and path (§7.1, §7.2) and download `omk.yaml`.
2. **Validate** it against the JSON Schema and the rules of §2, the rules on `command`, `env`,
   arguments and model files included. Refuse a manifest whose `omk` is a version you do not
   implement, and say so.
3. **Choose a platform** (§6) and check `requires` (§2.5).
4. **Fetch** the model files and that platform's assets: from the store, from other tools' caches
   (§8.4), from the kit's host, or from each file's `url`, under the store's locks (§8.3). Verify
   every SHA-256 (§3), and stop any download at the declared size.
5. **Check before anything runs**: the kit folder holds only listed files (§1), the model files are
   data by their content (§2.2), a python engine's module is in its wheels (§2.3), and the engine
   assets are authentic (§3).
6. **Prepare the engine**: unpack the archives, or create the Python environment (§2.3).
7. **Start** `launch.command` with `launch.args` filled in, from the kit root, wait for
   `launch.ready`, check that the engine does not answer on the network (§2.3), and use the API at
   `launch.api`, sending the recipe's sampling and reasoning fields with each request (§2.6).

A client that also tests kits follows §5 exactly. The [`omk`](../cmd/omk) command is one complete
client, under the same license as this specification; an application may run it, with `--json`,
instead of writing its own.

## 10. Security considerations

A kit starts a program on the user's machine. This section says what the format protects against,
where each rule is, and what it leaves to the user. Vulnerabilities in the format or in `omk` are
reported privately, as [SECURITY.md](../SECURITY.md) explains.

### 10.1 What the format protects against

| Threat | Protection |
|---|---|
| A file altered on its way: a mirror, a cache, a torrent, a disk | every file is checked against its SHA-256 before it is used (§1, §3) |
| A kit whose parts were replaced, with hashes updated to match | authenticity: each part is checked against the URL it names; an engine part that URL publishes differently never runs, and one it does not have runs only if the user explicitly accepts an unverified engine (§3) |
| A kit that names a known publisher but carries other bytes, used while offline | an engine runs only after its files were confirmed with the publisher once (§3) |
| An engine that is not the published one | the engine is the publisher's release, byte for byte (§4), checked before it runs (§3) |
| A manifest that starts another program, or an interpreter with code in its arguments | `command` is a server program inside `{engine}`, or a module of the kit's wheels (§2.3) |
| A manifest that injects code into the engine through its environment | `env` holds only listed settings, without paths (§2.3) |
| Code disguised as model files, or extra files beside them | model files are data, judged by their content; unlisted files are refused (§1, §2.2) |
| Files written outside the kit or the store | no `..`, no absolute paths, no symbolic links (§1); archive entries and links stay inside their folder, also through links planted by an earlier archive (§2.3); names and URLs become plain folder names (§7, §8.2) |
| An archive or a source that never ends | an archive may expand to a bounded size; a download stops at the declared size (§2.2, §2.3) |
| Two clients writing the same file | locks on every blob and prepared folder (§8.3) |
| Two kits with the same name | names include the host and the publisher (§7) |
| An engine reachable from the network | no open addresses in the arguments, and a check after the start (§2.3) |

### 10.2 What it does not protect against

- **Trusting the publisher.** A name says who published a kit, not that they are honest. A
  publisher can pair a genuine engine with weights that behave badly, and a name one letter away
  from a known publisher can be someone else. Anyone can publish an engine, a fork of a known one
  included, and a kit can put any engine in its name. The files are checked against where they
  were published, not against what the name says. As with any package registry, the user chooses
  whom to trust, and a client shows the full name of the kit and where its engine comes from.
- **The engine's own arguments.** Arguments are read by the engine, and every engine has options
  that widen what it does: loading code a model repository ships, serving files, opening a port.
  No list of forbidden arguments could be complete across engines, so the format does not pretend
  to have one beyond the network addresses of §2.3. Running a kit is accepting how its engine
  treats its arguments.
- **Flaws in the engines.** An engine can have bugs that a crafted model file exploits. The format
  keeps the engine as its authors released it, so their fixes reach kits as new versions; it
  cannot fix the engine.
- **What the model says.** A kit makes a model run. What the model answers, and what an
  application does with its answers, is outside this specification.
- **The machine itself.** A client trusts its own store and the system it runs on.

### 10.3 Rules for clients

A client that follows this specification refuses, before anything runs, a manifest that breaks
§2.2 or §2.3, a file that fails integrity, an unlisted file, and an engine that fails authenticity.
It never asks the user to set the other checks
aside for a kit; a user who wants to run something else can run it by hand (§6).
