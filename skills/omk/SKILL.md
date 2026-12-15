---
name: omk
description: >-
  Work with Open Model Kit (OMK) and the `omk` CLI to install, pull, verify, run, test, build,
  and publish ready-to-run open-weight AI model kits, author valid `omk.yaml` manifests, or
  integrate OMK into an application via `omk --json`. Use whenever the user mentions Open Model
  Kit, `omk`, `omk.yaml`, packaging a local AI model with its engine and recipe, publishing a
  model kit to Hugging Face, or driving `omk` from an app.
---

# Open Model Kit (`omk`)

Open Model Kit (OMK) is an open format that packs model weights, the exact official engine release
they were tested with, the launch recipe, and real hardware measurements into one plain folder
described by `omk.yaml`.

## 1. Install `omk`

Check `command -v omk` first. If missing, install the single binary

```bash
# macOS and Linux
curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.ps1 | iex
```

## 2. Use kits

```bash
omk run <author>/<kit>           # pull if needed, verify, and chat in the terminal
omk pull <author>/<kit>          # check machine requirements and download missing files
omk check <kit>                  # check whether this machine meets the kit's requirements
omk verify <kit> --source        # verify file hashes locally and against original publishers
omk test <kit>                   # run the standard benchmark and record results in the kit
omk info <kit>                   # inspect manifest metadata and measurements
omk list                         # list installed kits
omk rm <kit>                     # remove a kit and any unreferenced files
omk store move <folder>          # move the shared local store to another disk
omk store set <folder>           # store future kits in another folder
```

Once pulled, the short kit name alone works (`omk run <kit>`). Specify a host or version as
`<host>/<author>/<kit>:<version>`. Files are deduplicated across kits and reused from existing
local model caches when hashes match.

## 3. Create and publish a kit

### Step 1. Prepare the folder

Put the model weights (and license file if required) in `model/`, and put the official, untouched
engine release archives under `engine/<os>-<arch>-<backend>/` (include only platforms you test).

```text
example-kit/
├── model/
└── engine/
    ├── macos-arm64-metal/
    ├── linux-x64-cuda/
    └── windows-x64-vulkan/
```

Platform names follow `<os>-<arch>-<backend>` (`os` is `macos`, `linux`, or `windows`; `arch` is
`arm64` or `x64`; `backend` is e.g. `metal`, `cuda`, `vulkan`, `rocm`, `cpu`).

### Step 2. Generate the starter `omk.yaml`

```bash
omk build ./example-kit -t <author>/<kit>
```

On the first run, `omk build` inspects `model/` and `engine/`, writes a starter `omk.yaml` with
`TODO` placeholders, and stops. It publishes nothing.

### Step 3. Complete `omk.yaml`

Fill in every `TODO` in `omk.yaml` before running `omk build` again. Read
[references/manifest.md](references/manifest.md) for the full manifest schema, allowed roles,
launch placeholders, and allowed `env` variables.

Key rules to avoid validation errors

- Quote version and hash strings (`omk: "0.1"`, `version: "1"`, `tested: "1.4.0"`).
- Keep weights and engine releases untouched from their original publishers and include their
  source `url` so `omk verify --source` and Hugging Face server-side copy work.
- `model.files` must contain exactly one file with `role: weights`.
- `engine.launch.command` must point to the server binary inside `{engine}/<path>` (for `binary`
  engines) or `["{python}", "-m", "<module>"]` (for `python` engines), never a shell or installer.
- The engine must bind to `127.0.0.1`, never `0.0.0.0` or `::`.
- No symlinks and no `..` path segments anywhere in the kit.

### Step 4. Hash, verify, test, and generate the model card

Run `omk build` again

```bash
omk build ./example-kit
```

This computes every SHA-256 hash, validates the manifest, checks that no model file carries
executable code, checks license files and credits, runs the standard test on the current machine,
and writes `README.md` (custom text outside `<!-- omk:start -->` and `<!-- omk:end -->` is kept).
Re-running `omk build` skips completed steps and invalidates stale tests if files or `recipe`
changed.

### Step 5. Publish the kit

```bash
omk push ./example-kit --dry-run    # preview what will be uploaded
omk push ./example-kit --private    # publish privately to inspect first
omk push ./example-kit              # publish to Hugging Face and tag v<version>
```

- Uses your Hugging Face token (`hf auth login` or `HF_TOKEN`).
- Weights already on Hugging Face with the same hash at `url` are copied server-side without
  leaving your machine.
- Published versions are immutable; bump `version` in `omk.yaml` for a new release.
- For any host other than Hugging Face, export the directory layout with
  `omk push ./example-kit --out <folder>` and upload with your own tool.
- Pass `--reference` to omit files that have a `url` (lighter upload, fetched from source on pull).

## 4. Integrate into an app

Drive `omk` programmatically with `--json` (`check`, `info`, `verify`, `run`, `test`, `pull`,
`list`). In JSON mode, `omk` writes one JSON object per line to stdout (`event` field), leaves
stderr empty, never prompts interactively, and `omk run --json` starts the engine and emits a
`ready` event with the local OpenAI-compatible `api` URL and `request` defaults.

Read [references/cli-json.md](references/cli-json.md) for the complete event table, error codes,
flags (`--yes`, `--force`, `--unverified-engine`), and example output.
