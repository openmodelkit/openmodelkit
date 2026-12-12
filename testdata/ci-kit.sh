#!/usr/bin/env bash
# Assembles a small real kit for CI: Qwen3 0.6B (Q8_0, official GGUF) with one llama.cpp release
# asset for the runner's platform. Inputs: PLATFORM, ASSET, COMMAND. Writes ./ci-kit, then lets
# omk compute the hashes.
set -euo pipefail

REV=23749fefcc72300e3a2ad315e1317431b06b590a
HF=https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/$REV
REL=https://github.com/ggml-org/llama.cpp/releases/download/b12977

mkdir -p ci-kit/model "ci-kit/engine/$PLATFORM"
curl -fsSL --retry 5 -o ci-kit/model/Qwen3-0.6B-Q8_0.gguf "$HF/Qwen3-0.6B-Q8_0.gguf"
curl -fsSL --retry 5 -o ci-kit/model/LICENSE "$HF/LICENSE"
curl -fsSL --retry 5 -o "ci-kit/engine/$PLATFORM/$ASSET" "$REL/$ASSET"

cat > ci-kit/omk.yaml <<YAML
omk: "0.1"
name: ci-kit
version: "1"
model:
  repo: Qwen/Qwen3-0.6B
  license: apache-2.0
  type: [text]
  quantization:
    by: Alibaba Qwen
    repo: Qwen/Qwen3-0.6B-GGUF
    variant: Q8_0
    revision: "$REV"
  files:
    - file: model/Qwen3-0.6B-Q8_0.gguf
      role: weights
      url: $HF/Qwen3-0.6B-Q8_0.gguf
    - file: model/LICENSE
      role: license
      url: $HF/LICENSE
engine:
  name: llama.cpp
  kind: binary
  tested: b12977
  platforms:
    $PLATFORM:
      assets:
        - file: engine/$PLATFORM/$ASSET
          url: $REL/$ASSET
  launch:
    command: ["$COMMAND"]
    args:
      - ["-m", "{weights}"]
      - ["--host", "127.0.0.1", "--port", "{port}"]
      - ["-c", "{context}"]
      - ["-np", "1"]
    ready: { http: /health }
    api: /v1
recipe:
  context: 16384
  sampling: { temperature: 0.6, top_p: 0.95, top_k: 20, min_p: 0 }
credits:
  model: Alibaba Qwen
  engine: ggml-org
  kit: CI
YAML

if [ -f omk.exe ]; then ./omk.exe hash ci-kit; else ./omk hash ci-kit; fi
