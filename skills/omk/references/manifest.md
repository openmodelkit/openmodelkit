# OMK 0.1 Manifest Reference (`omk.yaml`)

Valid manifests conform to `schema/omk-0.1.schema.json` (YAML 1.2).

## Annotated example

```yaml
omk: "0.1"
name: Example-30B-A3B-Q4_K_M-exampleengine   # the kit is published as <org>/<name>-OMK
version: "1"

model:
  repo: acme/Example-30B-A3B
  license: apache-2.0
  type: [text]                         # text, image, video, audio, embedding
  capabilities: [vision, tools, reasoning]
  openness: open-weights               # open-weights or open-source
  quantization:
    by: Example Labs
    repo: example-labs/Example-30B-A3B-GGUF
    variant: Q4_K_M
    revision: "<commit>"
  sources:
    paper: "https://example.org/paper"
  load: file                           # file (default) or folder
  files:
    - file: model/Example-30B-A3B-Q4_K_M-00001-of-00002.gguf
      role: weights
      url: https://example.org/example-labs/Example-30B-A3B-GGUF/<commit>/Example-30B-A3B-Q4_K_M-00001-of-00002.gguf
      sha256: "<64-hex>"
      size: 19912345600
    - file: model/Example-30B-A3B-Q4_K_M-00002-of-00002.gguf
      role: weights-part
      url: "<url>"
      sha256: "<64-hex>"
      size: 2412345600
    - file: model/LICENSE
      role: license
      sha256: "<64-hex>"
      size: 11357

engine:
  name: example-engine
  kind: binary                         # binary or python
  release: https://example.org/example-engine/releases/v1.4.0
  compatible: ">=1.4.0"
  tested: "1.4.0"
  platforms:
    macos-arm64-metal:
      assets:
        - file: engine/macos-arm64-metal/example-engine-1.4.0-macos-arm64.tar.gz
          url: https://example.org/example-engine/releases/v1.4.0/example-engine-1.4.0-macos-arm64.tar.gz
          sha256: "<64-hex>"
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
    ui: /                              # optional: the engine's own web page
    model: example                     # optional: the model name to send, for engines that need one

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
      high: { reasoning_effort: high }
      low: { reasoning_effort: low }
      none: { reasoning_effort: none }

credits:
  model: Acme
  quantization: Example Labs
  engine: Example Engine authors
  kit: "<kit author>"
  attribution: "<required attribution text, if any>"

# tested_on: written by omk test / omk build, one line per machine the kit was run on. Never by hand.
```

## Model file roles

- `weights` primary model file (exactly one required per kit; first part if split)
- `weights-part` additional shards of split weights
- `mmproj` multimodal projector
- `draft` speculative decoding draft model
- `config` model configuration file
- `tokenizer` tokenizer file
- `license` license file
- `notice` notice file
- `other` any other required non-code asset

## Platforms

Format `<os>-<arch>-<backend>` matching `^[a-z0-9]+-[a-z0-9]+-[a-z0-9]+$`.

- `os` `macos`, `linux`, `windows`
- `arch` `arm64`, `x64`
- `backend` `metal`, `mlx`, `cpu`, `cuda12`, `cuda13`, `vulkan`, `rocm`, `sycl`

A platform entry under `engine.platforms.<platform>` may override `command` and add `env`.

## Engine kinds

- `binary` assets are `.tar.gz`, `.tgz`, `.tar`, or `.zip` archives unpacked into `{engine}`.
- `python` one `role: python` archive (`install_only` build of `python-build-standalone`) plus all
  required `.whl` assets (`role: wheel`). Installed offline into a clean venv with no index.

## Launch placeholders

Used in `engine.launch.command` and `engine.launch.args`. Grouping an argument pair as a nested
list (e.g. `["--projector", "{mmproj}"]`) drops the whole group when the placeholder is empty.

| Placeholder | Value |
|---|---|
| `{engine}` | folder where binary engine assets were unpacked |
| `{python}` | Python interpreter path (`python` kind) |
| `{kit}` | kit root folder |
| `{weights}` | `weights` file path (or parent folder when `load: folder`) |
| `{mmproj}`, `{draft}` | file path for that role, if present |
| `{port}` | free local port chosen by the client |
| `{context}` | `recipe.context` |
| `{sampling.<name>}` | value from `recipe.sampling` |
| `{recipe.args}` | expands to `recipe.args` (must be its own element in `args`) |

## Allowed `env` variables

Values must not contain `/`, `\`, or placeholders. Allowed names

- Exact `HF_HUB_OFFLINE`, `TRANSFORMERS_OFFLINE`, `HF_DATASETS_OFFLINE`,
  `TOKENIZERS_PARALLELISM`, `CUDA_VISIBLE_DEVICES`, `CUDA_DEVICE_ORDER`, `CUDA_MODULE_LOADING`,
  `HIP_VISIBLE_DEVICES`, `ROCR_VISIBLE_DEVICES`, `GPU_DEVICE_ORDINAL`, `ONEAPI_DEVICE_SELECTOR`,
  `ZE_AFFINITY_MASK`, `PYTHONUNBUFFERED`, `PYTHONIOENCODING`, `PYTHONUTF8`,
  `PYTORCH_ENABLE_MPS_FALLBACK`
- Prefixes `GGML_`, `LLAMA_`, `MLX_`, `OMP_`, `MKL_`, `OPENBLAS_`, `VECLIB_`, `BLIS_`, `HF_HUB_`
