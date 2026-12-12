# omk: the command-line tool

Try it with a real kit, Prism ML's Bonsai 2.5 for Apple Silicon (16 GB of memory, 8.2 GB to
download):

```bash
curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh
omk run openmodelkit/Ternary-Bonsai-2.5-27B-PQ2_0
```

`omk` is a small command-line tool that checks, verifies, runs and tests kits. One binary, no
dependencies, for macOS, Linux and Windows.

## Install

```bash
# macOS and Linux
curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.ps1 | iex
```

## Commands

```bash
omk run <user>/<kit>           # download it if needed, then chat with it in the terminal
omk pull <user>/<kit>          # get a kit: checks your machine, then fetches only what you lack
omk check <kit>                # does this machine meet the kit's requirements?
omk verify <kit> --source      # are the files intact, and are they the ones their authors published?
omk test <kit>                 # run the standard test and add the result to the kit
omk list                       # the kits you have
omk rm <kit>                   # remove one, and the files no other kit uses
```

A kit name is `user/kit`, like `acme/My-Model-Q4_K_M`: on the default host unless a host comes
first (`example.org/acme/my-kit`), with an optional `:version`. Once pulled, its last part alone is
enough (`omk run My-Model-Q4_K_M`). Files are kept once in a store shared by every client that
follows the spec, and files already on your computer in other tools' model caches are reused
instead of downloaded. A download that is interrupted continues from where it stopped when the same
command runs again.

To keep kits on another disk, `omk store move /Volumes/Models/OpenModelKit` moves them there, and
`omk store set <folder>` makes new kits go there.

Apps can drive `omk` with `--json`: one JSON event per line, described in
[cli-json.md](cli-json.md). Kit authors fill in every hash with `omk hash <kit>`. To build your own
client, the specification has a step-by-step section:
[§9](../spec/omk-0.1.md#9-implementing-a-client).

At every start `omk` checks whether a newer release of `omk` exists and, if so, says how to update;
it never updates itself and sends nothing about you or your machine. `OMK_NO_UPDATE_CHECK=1` turns
it off.

`omk` knows no engine by name: what to unpack, how to start it and how to talk to it is in the
kit's manifest. Native engines and Python engines are described the same way.
