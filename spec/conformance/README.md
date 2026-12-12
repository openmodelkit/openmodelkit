# Conformance vectors

Files a second client can check itself against. Each vector gives an input and the exact output
this specification requires.

## `fingerprint/`

`omk.yaml` is a manifest; for each of its platforms, the folder of that name holds:

- `canonical.json`: the canonical JSON (RFC 8785) of the object with the keys `recipe`, `launch`,
  `command` and `env`, as §5.3 defines it, with no newline at the end;
- `lines.txt`: the lines whose SHA-256 is the fingerprint, joined with `\n`, with no newline at the
  end; the last one is `recipe  ` followed by the SHA-256 of `canonical.json`;
- `fingerprint.txt`: the fingerprint.

A client conforms when it produces these three from `omk.yaml`. With standard tools:

```bash
printf '%s' "$(cat fingerprint/macos-arm64-metal/lines.txt)" | shasum -a 256
```

prints the value in `fingerprint.txt`.
