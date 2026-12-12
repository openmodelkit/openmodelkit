# Security

Open Model Kit runs programs on people's machines, so security problems in the format or in `omk`
are handled privately until they are fixed.

## Reporting a vulnerability

**Do not open a public issue.** Instead:

1. Open the [Security tab](https://github.com/openmodelkit/openmodelkit/security) of this
   repository.
2. Click **Report a vulnerability**.
3. Describe what you found: what is affected (the specification, `omk`, a version), how to
   reproduce it, and what an attacker could do with it. A small kit or manifest that shows the
   problem helps most.

Only the maintainers see the report. We answer within 7 days, work out the fix with you in a
private advisory, and publish the fix and the advisory together, crediting you unless you prefer
otherwise. Where it applies, we request a CVE.

## What counts

- A manifest, a kit or a source that makes `omk` run code other than the kit's engine, write
  outside its folders, or accept a file that does not match its hash or its source.
- A way around a rule of the specification's
  [security considerations](spec/omk-0.1.md#10-security-considerations).
- A flaw in the specification itself that lets any client following it be fooled.

A bug in an engine (llama.cpp, MLX, …) belongs to its own project: report it there. A kit that is
published with bad intent is reported to the host that serves it.

## Supported versions

Fixes go into the latest release of `omk` and the current version of the specification.
