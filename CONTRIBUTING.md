# Contributing

By contributing to Open Model Kit in any form (a pull request, a patch, text in an issue), you agree
to release your contribution under the Apache License 2.0 that you find in the [LICENSE](LICENSE)
file. Section 5 of that license says the same.

## How to use issues

Issues are for three things:

- **bugs** in `omk`, the schema or the examples;
- **errors or gaps in the specification**: something ambiguous, contradictory, or impossible to
  implement;
- **detailed proposals**: a new field, a new engine kind, a new platform name, a change to the test
  procedure.

For a bug, write what you ran, what you expected and what happened, with `omk version` and the
output of `omk check <kit> --json`.

A security problem is not an issue: report it privately, as [SECURITY.md](SECURITY.md) explains.

## How to propose a change to the format

1. **Do not start with the code or the text.** A change to the format affects every kit and every
   client that reads kits, so open an issue first and explain what you want to change and why. Real
   cases matter most: the model, the engine and the machine where the current format falls short.
2. **Say what it breaks.** Clients ignore fields they do not know, so a new optional field breaks
   nothing; a changed meaning or a new required field does. Say which one yours is.
3. **Once a maintainer agrees**, open a pull request that changes the specification, the schema and
   `omk` together. A field that exists in the text but not in the schema, or the other way round,
   is not accepted.

Where [model.yaml](https://github.com/modelyaml/modelyaml) already has a field for the same thing,
use its name and meaning. What OMK builds on, and what it adds: [docs/prior-art.md](docs/prior-art.md).

## How to send a pull request

1. Fork the repository and create a branch for your change.
2. Keep the change to one thing.
3. Before you push, run:

   ```bash
   go vet ./...
   go test ./...
   ```

   Code that touches a platform should build for all of them:

   ```bash
   for t in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
     CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build -o /dev/null ./cmd/omk
   done
   ```

4. Open the pull request and say what it changes and how you tested it.

For a small fix (a typo, a broken link, an obvious bug), just open the pull request.

## Test results and kits

Results of `omk test` belong to the kit that was tested, not to this repository: send them to the
kit's maintainer, who decides whether they enter its `tested_on` list (spec §5.4).

New kits are published by their authors wherever they like. This repository holds the format and
`omk`, not the kits.

## The name

The project is "Open Model Kit", or "OMK" for short, and what it describes is a "kit". Always
write the name whole or as OMK, never shortened to another word, so it cannot be confused with other
projects. A kit or a client that follows the specification may say so with the name; one that does
not, may not.

## Who decides

Open Model Kit has a lead maintainer, Leonardo Barbucci, who started it. While the project is
young, the lead maintainer sets its direction and has the final word on changes to the format, on
releases, and on who becomes a maintainer.

The maintainers listed in [MAINTAINERS.md](MAINTAINERS.md) review proposals and pull requests. They
are chosen by the lead maintainer among people who have contributed steadily and well.

Decisions are made in the open: a change to the format is discussed in an issue first, and the
reasons for the decision are written there.

This model is meant for the start. As more people maintain the project, decisions will move to the
maintainers as a group, and the project may join a neutral foundation. Any such change will be
proposed in an issue and recorded here.

We are few, so an issue or a pull request can wait a while. That is not a lack of interest. If you
think yours matters, explain why in the issue, and invite the people who need it to say so too.

Thank you.
