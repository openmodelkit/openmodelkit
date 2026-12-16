# Changelog

Changes to `omk` and to the specification, newest first. Changes to the format are marked
*Spec*, since they matter to everyone who publishes kits or writes a client. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.3.2] - 2026-12-16

### Fixed

- `omk build` could write a first manifest that named the wrong file as the weights: with several
  model files that could each be the main one, it took the first by name and called the others
  parts of it. It now leaves their roles as TODO for the author.
- `omk build -t` forgot the name when the build stopped before the end (TODOs, a missing test), so
  `omk push` asked for it again. The name is now remembered as soon as it is given.

## [0.3.1] - 2026-12-14

### Fixed

- A kit could refuse to start the second time it ran: an engine that keeps a cache beside the files
  it reads left a file the manifest does not list. `omk` now keeps the folders of a kit in the store
  read-only, and opens them only for its own changes. A kit pulled before is sealed on its next run.
  Windows lets programs write into read-only folders, so there nothing changes.
- *Spec*: a client should keep the folders of a kit read-only once the kit is complete.

## [0.3.0] - 2026-12-14

### Changed

- *Spec*: a model file may also be raw data under `.experts` and `.pack`, where some engines keep a
  model's experts or its draft model beside the main file. Like every raw data file, they are
  refused when they show a sign of code.
- *Spec*: before `-OMK`, a kit's name should carry its engine, written as its authors name it, in
  lower case, with no dots or hyphens. The engine in a name is a label for people. A client never
  relies on it, and shows where the engine really comes from.
- The kits published by the project are renamed to carry their engine. The old names still work.
- The specification's examples use invented names for models, engines and publishers.

## [0.2.0] - 2026-12-13

Publishing a kit now takes two commands.

### Added

- `omk build <folder>` prepares a kit for publishing and publishes nothing. With no `omk.yaml` it
  writes a first one from the files in the folder and marks with `TODO` what only the author
  knows. Then it computes the hashes, checks the manifest, the folder and the model files, runs
  the standard test on this machine and writes the model card from the manifest and the
  measurements. Run again, it redoes only what changed. `-t org/kit` names the kit for the card.
- `omk push <folder> org/kit` publishes a kit to Hugging Face and tags its version. A file already
  on Hugging Face with the same hash, at the `url` the manifest gives, is copied there
  server-side and never leaves your machine. `--dry-run`, `--private`, `--reference` (publish
  files that have a `url` only as that link) and `--upload-all`. A version already published is
  refused.
- `omk push --out <folder>` writes a kit the way any other host serves it, for you to upload with
  your own tool.
- The kit folder remembers where it was published, in `.omk/destinations`, so later builds and
  pushes need no name.
- *Spec*: `credits.attribution`, optional, for the sentence a model's authors ask to be shown
  wherever it is redistributed. The model card and `omk info` show it.

### Changed

- *Spec*: kit names should end in `-OMK`, and kits on hosts with tags should carry the tag `omk`.
  Neither makes a folder a kit; only a valid `omk.yaml` does.
- *Spec*: the publisher of a kit answers for the right to redistribute its files and for meeting
  their licenses. Checks made by a client are aids.
- *Spec*: a kit folder on its author's machine may hold a `.omk` folder for tools' own state. It
  is not part of the kit and is never published.

## [0.1.0] - 2026-12-12

First release: specification 0.1, its JSON schema, and `omk` with `run`, `pull`, `verify`,
`check`, `test`, `list`, `rm`, `hash`, `store` and `info`, for macOS, Linux and Windows.

[0.3.2]: https://github.com/openmodelkit/openmodelkit/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/openmodelkit/openmodelkit/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/openmodelkit/openmodelkit/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/openmodelkit/openmodelkit/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/openmodelkit/openmodelkit/releases/tag/v0.1.0
