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

### Step 0. Check that the engine can go in a kit

A kit starts its engine directly: no setup script, no installer, no config file written at
install time. Before writing anything, check the user's engine against every requirement below
and tell the user each one that fails.

1. **Published release.** Every engine file is a published release asset (a GitHub release,
   PyPI, another URL), byte for byte. A local build is not enough.
2. **Starts directly.** `binary`: an archive holding a server program. `python`: a
   python-build-standalone `install_only` interpreter plus the complete set of wheels, started
   as `python -m <module>`. Never a shell script.
3. **Serves HTTP itself.** An OpenAI-compatible API on `127.0.0.1`, a path that answers `200`
   when ready, the port taken from an argument. An engine that talks over stdin/stdout needs
   its HTTP server in the same release.
4. **Configured by arguments.** Model paths, port and context come from arguments (`{kit}`,
   `{weights}`, `{port}`, `{context}`). A config file with absolute paths cannot work: the kit
   lives in a different folder on every machine.
5. **Allowed environment only** (see [references/manifest.md](references/manifest.md)), values
   without paths. Every other setting is an argument, so it shows in `recipe.args`. An engine
   configured by environment variables gets an entry point that takes them as arguments and
   sets them itself.
6. **Model files are data**, in a format OMK accepts (see the spec's list: GGUF, safetensors,
   plain text, raw tensor data and others; never code or pickle). A kit only points to files
   already published, each with its `url`: the host copies them on its side, nobody uploads
   weights and nobody converts anything. If the engine needs the model in its own layout
   (converted, sliced or repacked files that a setup script writes on each machine), that layout
   must be published once on its own, as a model repository, the way quantizers publish theirs;
   the kit then points to it. Never put such files in the kit and never generate them at first
   start. Before publishing, tell the user how much `omk push --dry-run` would upload: more than
   a few MB means a file in the kit should have been published on its own.
7. **Writes nothing in the kit.** A kit's folders are read-only once installed. Logs, caches and
   other state go to a folder of the engine's own (an argument, or a default in the user's cache).

When a requirement fails:

- **The user owns the engine**: propose a kit-ready release. Usually a small entry point
  (`python -m <engine>` or a server binary) that takes the model folder, host, port, context and
  every tuning setting as arguments (so the recipe lives in `recipe.args`, not hidden in the
  engine) and writes any config it needs internally. It is published as a release asset (a
  wheel for Python, an archive for binaries). Make the change in their repository and let them
  review it and publish the release (a pre-release is fine). Build the kit only from the files
  that release publishes, downloaded from it: a local build that the release will rebuild can
  differ by a byte, and the kit would then not verify.
- **Someone else owns it**: tell the user what is missing and offer to draft an issue for the
  engine's authors. Never patch, rebuild or repackage someone else's engine.
- **The gap is in OMK** (a setting that loads nothing, a data format it refuses): tell the user
  and suggest an issue on github.com/openmodelkit/openmodelkit.

### Step 1. Prepare the folder

Put the model files and the model's license file in `model/` from the start (adding a file later
changes the kit and invalidates its test), and put the official, untouched engine release
archives under `engine/<os>-<arch>-<backend>/` (include only platforms you test).

```text
example-kit/
├── model/
└── engine/
    ├── macos-arm64-metal/
    ├── linux-x64-cuda12/
    └── windows-x64-vulkan/
```

Platform names follow `<os>-<arch>-<backend>` (`os` is `macos`, `linux`, or `windows`; `arch` is
`arm64` or `x64`; `backend` is `metal`, `mlx`, `cpu`, `cuda12`, `cuda13`, `vulkan`, `rocm`, or
`sycl`).

For a `python` engine, the platform folder holds a python-build-standalone `install_only` archive
(from its GitHub releases; in its `url`, write `+` as `%2B`) and every wheel the engine needs, for
the same Python version. Pip resolves the set; OMK never does. `<engine>` is the engine's name on
PyPI or the URL of its wheel in the engine's published release, and `<wheel-platform-tag>` is
the platform part of that wheel's file name (for example `macosx_14_0_arm64`).

```bash
pip install --dry-run --ignore-installed --only-binary=:all: \
  --platform <wheel-platform-tag> --python-version <x.y> --report report.json <engine>
```

Download into `engine/<platform>/` exactly the wheels listed in `report.json` (each
`install[].download_info.url`), and use that same address as the wheel's `url` in `omk.yaml`.

### Step 2. Generate the starter `omk.yaml`

```bash
omk build ./example-kit -t <author>/<kit>
```

On the first run, `omk build` inspects `model/` and `engine/`, writes a starter `omk.yaml` with
`TODO` placeholders, and stops. It publishes nothing. `-t` is remembered for later builds and
`omk push`.

Names (spec §7): the manifest `name` is the model and quantization followed by the engine's name
in lower case with no dots or hyphens (`Example-30B-A3B-Q4_K_M-exampleengine`), and the kit is
published as `<org>/<name>-OMK`. The starter manifest uses the folder's name: correct it.

### Step 3. Complete `omk.yaml`

Fill in every `TODO` in `omk.yaml` before running `omk build` again. Read
[references/manifest.md](references/manifest.md) for the full manifest schema, allowed roles,
launch placeholders, and allowed `env` variables.

Key rules to avoid validation errors

- Quote version and hash strings (`omk: "0.1"`, `version: "1"`, `tested: "1.4.0"`).
- Keep weights and engine releases untouched from their original publishers and include their
  source `url` so `omk verify --source` and Hugging Face server-side copy work.
- Before writing a `url`, check that the local file's SHA-256 is the one published there (Hugging
  Face shows it on the file's page and in the `X-Linked-Etag` header). A file can carry another
  file's name; a wrong `url` fails verification. When the hash differs, find the published file
  that has it, or use the published file instead; never upload a local copy of a published file.
- `model.files` must contain exactly one file with `role: weights`, the model's main file (the
  first shard if split). Check every role the starter manifest guessed. Set `load: folder` when
  the engine takes a folder rather than a file; `{weights}` is then that folder.
- Add a `requires` block for each platform: the memory, and the minimum OS, the kit needs.
- One recipe per kit. `recipe` holds the exact settings that were tested; settings that differ by
  machine (memory, chip generation) make separate kits, each tested where it runs.
- `reasoning.levels` are the request fields that select each level, as the engine and the model's
  template accept them (read the engine's docs or code if unsure).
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

The test starts the engine with the model: it needs the memory in `requires`, free, and takes
minutes. Run `omk build --no-test` first to check everything else, check free memory, then run the
test. A kit cannot be published, not even with `omk push --dry-run`, without a test result.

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

Finish by giving the user the kit's name and the one command anyone can use to try it:
`omk run <author>/<kit>`.

## 4. Integrate into an app

Drive `omk` programmatically with `--json` (`check`, `info`, `verify`, `run`, `test`, `pull`,
`list`). In JSON mode, `omk` writes one JSON object per line to stdout (`event` field), leaves
stderr empty, never prompts interactively, and `omk run --json` starts the engine and emits a
`ready` event with the local OpenAI-compatible `api` URL and `request` defaults.

Read [references/cli-json.md](references/cli-json.md) for the complete event table, error codes,
flags (`--yes`, `--force`, `--unverified-engine`), and example output.
