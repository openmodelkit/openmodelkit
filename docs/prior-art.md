# Prior art

OMK builds on existing work rather than competing with it.

- **model.yaml** (modelyaml.org) describes a model's variants and presets across formats. A kit
  adds the exact engine build and the tests that show it works.
- **llamafile** bundles a model and llama.cpp into one executable file. A kit keeps the engine as
  its authors released it, and works with any engine.
- **KitOps ModelKits and the CNCF ModelPack specification** package model artifacts for OCI
  registries. A kit is plain files on any host, and adds how they run and the proof.
- **Ollama's Modelfile** pairs a model with run parameters inside one runner. A kit is not tied to
  a runner.

Where an existing format already has a field for the same thing, a new OMK field takes the same
name and meaning.
