# Standard test prompts

The three prompts of the Open Model Kit test procedure ([spec §5](../omk-0.1.md#5-how-a-kit-is-tested)).
Each file is the exact text of the user message, UTF-8, sent as is.

| File | Tokens (Qwen) | Tokens (LFM3) | Tokens (Inkling 2) | SHA-256 |
|---|---|---|---|---|
| `short.txt` | 129 | 127 | 131 | `624fb31837b0d74101ec8ab2ab66569816696957b53883a3ea6de59c0da15480` |
| `medium.txt` | 4,102 | 4,108 | 4,325 | `1491b87e6b15c9dc9d6c878e56e56f0b479ee780e2dfb553b92cfe0d461aaf00` |
| `long.txt` | 14,212 | 14,271 | 15,061 | `a8230af3c921873dfd9c1c9bb4ee0870e6960a60f49abeba3076fbbe68bcf486` |

Counted with `llama-tokenize` (llama.cpp b12977) on each model's own tokenizer.

## Sources

- `short.txt` was written for this specification and is under its license.
- `medium.txt` and `long.txt` contain the opening of *On the Origin of Species* by Charles Darwin
  (first edition, 1859), which is in the public domain. The text was taken from Project Gutenberg
  eBook #1228; the Project Gutenberg header, footer and trademark were removed, as its license
  allows for public-domain works. Curly quotes were made straight and wrapped lines joined into
  paragraphs. Each file starts with the same instruction, which asks for a summary of at least 800
  words, so that every model has a reason to generate the full 512 output tokens.

The prompts are part of the specification version: results measured with different prompts are not
comparable, so the files change only with a new version of the spec.
