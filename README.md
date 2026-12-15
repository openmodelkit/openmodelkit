# Open Model Kit™

**Open-weight AI models, ready to run.**

Running an open-weight AI model on your own computer takes more than downloading its weights. You
also need the right engine, the right settings, and a machine that can actually run it. When those
pieces travel separately, trying a model or comparing engines means assembling everything by hand
every time.

Open Model Kit is an open format that packs a tested combination into one ready-to-run kit: the
model weights, the exact engine build they were tested with, the settings to run them well, and
measured results on real machines.

Instead of rebuilding a setup from scattered guides, anyone can pick a kit, check whether it fits
their device, verify that every file is authentic, and run it offline.

## What a kit contains

| Part | |
|---|---|
| **Weights** | The model files, with clear credit to who trained and quantized them. |
| **Engine** | The exact official release of the engine the kit was tested on, untouched. |
| **Recipe** | The launch options, context size, and sampling settings that make the model work at its best. |
| **Hardware** | The minimum requirements, plus real speed and memory measurements on tested devices. |

Everything lives in a plain folder described by a single manifest file. Making a kit does not mean
training a model: anyone who gets a model running well can share their working setup as a kit.

## Principles

1. **Complete.** A kit holds everything needed to run the model. Once it is on your device, nothing
   has to stay online.
2. **Reproducible.** Same weights, same engine build, same recipe: the same behaviour on the same
   machine.
3. **Tested, not claimed.** A kit records the real machines it ran on, with measured speed and
   memory. Every new test adds evidence.
4. **Attributed.** Every kit names who trained the model, who quantized it, who built the engine,
   and who packaged the kit.
5. **Original, untouched.** Weights and engines stay identical to what their authors published.
   Every file can be checked against its original publisher before anything runs.
6. **Agnostic.** Any open-weight model, any engine, any operating system, any host. A kit is plain
   files and their hashes, so any tool or app can use the same format and share the same local
   store.

## Why not existing solutions?

Existing local AI apps and runtimes are tied to their own stack and can only support the models and
engines they integrate. As both open-weight models and specialized engines keep multiplying, the
number of optimized combinations grows exponentially, and no single app can keep up with all of them.

Open Model Kit sits at a different layer. It is an open packaging format for any working combination
of weights, engine build, and settings. Whenever a new architecture, quantization format, or faster
engine arrives, anyone who gets it running well on their machine can package that setup as a kit so
others can verify and run it right away. Any app or runtime can adopt the format and share the same
local store.

See [Prior art](docs/prior-art.md) for how OMK relates to existing formats and tools.

## Start using Open Model Kit

Use `omk`, the reference tool for macOS, Linux, and Windows, or read the specification to build
support into your own app.

**1. Install `omk`**

macOS and Linux

```bash
curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh
```

Windows (PowerShell)

```powershell
irm https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.ps1 | iex
```

**2. Run a kit.** `omk` checks whether your machine fits, verifies every file, and starts the model
offline.

```bash
omk run <author>/<kit>
```

**3. Share your own.** Choose a folder, put the weights in `model/`, and put the official engine
release for each target platform under `engine/` (one folder per `<os>-<arch>-<backend>`).

```text
example-kit/
├── model/                  # weights and license
└── engine/                 # include only the platforms you tested
    ├── macos-arm64-metal/
    ├── linux-x64-cuda/
    ├── windows-x64-vulkan/
    └── ...
```

Run `omk build`. On the first run it creates a starter `omk.yaml` with `TODO` fields for how to
launch the engine, the recipe settings, credits, and license. Fill them in and run it again to hash
every file, run the standard test, and generate `README.md`.

```bash
omk build ./example-kit -t <author>/<kit>
```

Publish the kit to Hugging Face with your token (`hf auth login` or `HF_TOKEN`), or pass
`--out <folder>` to export for any other host. Weights already on the Hub are copied server-side
and never leave your machine.

```bash
omk push ./example-kit
```

**4. Let your coding agent do it.** Install the `omk` skill so your agent can pull, run, build, and
publish kits without you writing `omk.yaml` by hand.

```bash
npx skills add openmodelkit/openmodelkit
```

## Learn more

- **[Install and run your first kit →](docs/cli.md)** CLI guide and commands
- **[Read Specification 0.1 →](spec/omk-0.1.md)** format, security model, and client guide
- **[Integrate into an app →](docs/cli-json.md)** JSON interface and shared store
- **[Contribute on GitHub →](CONTRIBUTING.md)** issues, format proposals, and source code

---

[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [Maintainers](MAINTAINERS.md) ·
[Apache-2.0](LICENSE)

Open Model Kit defines the format and tools. Each kit author is responsible for the licenses and
redistribution rights of what they publish.
