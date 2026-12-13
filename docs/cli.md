# omk: the command-line tool

Try it with a real kit, Prism ML's Bonsai 2.5 for Apple Silicon (16 GB of memory, 8.2 GB to
download):

```bash
curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh
omk run openmodelkit/Ternary-Bonsai-2.5-27B-PQ2_0-prism-OMK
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

A kit name is `user/kit`, like `acme/My-Model-Q4_K_M-llamacpp-OMK`: on the default host unless a host comes
first (`example.org/acme/my-kit`), with an optional `:version`. Once pulled, its last part alone is
enough (`omk run My-Model-Q4_K_M-llamacpp-OMK`). Files are kept once in a store shared by every client that
follows the spec, and files already on your computer in other tools' model caches are reused
instead of downloaded. A download that is interrupted continues from where it stopped when the same
command runs again.

To keep kits on another disk, `omk store move /Volumes/Models/OpenModelKit` moves them there, and
`omk store set <folder>` makes new kits go there.

## Publishing a kit

Put the model files in `model/` and the engine's release assets, as published, in
`engine/<platform>/` (for example `engine/macos-arm64-metal/`), then:

```bash
omk build ./My-Model-Q4_K_M -t acme/My-Model-Q4_K_M-llamacpp-OMK
```

`omk build` prepares the folder and publishes nothing. When there is no `omk.yaml` it writes a
first one from the files, with `TODO` where only you know the answer (the model's repository and
license, the credits), and stops to let you fill them in. Run it again and it computes every hash,
checks the manifest, that the folder holds only what it lists and that no model file carries code,
that the license file the license requires is there and the credits are complete. It then runs the
standard test on this machine and adds the result, and writes the model card (`README.md`) from the
manifest and the measurements. `-t` is the name people will run the kit by, for the card's
commands.

Every step is skipped when its result is already there, so `omk build` can be run again after each
change. A test measured on files or a recipe that have since changed no longer describes the kit
and is removed. The card's generated part sits between `<!-- omk:start -->` and `<!-- omk:end -->`.
Your own text outside those lines is kept. A `README.md` you wrote yourself is never
replaced unless you pass `--card`.

Then publish it:

```bash
omk push ./My-Model-Q4_K_M acme/My-Model-Q4_K_M-llamacpp-OMK
```

`omk push` uploads the kit to Hugging Face with your token (`hf auth login`, or `HF_TOKEN`) and
tags the version, `v1` for `version: "1"`. A file that is already on Hugging Face with the same
hash, at the `url` the manifest gives, is copied there server-side and does not leave your machine.
So publishing a kit of weights someone else published sends only the engine, the manifest and the
card. A version that is already published is refused, since it never changes; raise `version` in
`omk.yaml` to publish a new one. `--dry-run` shows what would be sent, and `--private` creates the
repository private so you can look at the kit before anyone else can.

The name, given to `omk build -t` or to `omk push`, is remembered in the folder, in
`.omk/destinations`, which is never published. After that `omk build ./My-Model-Q4_K_M` and
`omk push ./My-Model-Q4_K_M` are enough.
Edit the file to change or add destinations.

`omk` uploads directly only to Hugging Face. For any other host, `--out <folder>` writes the kit the
way a host serves it (`<org>/<kit>/v<N>/` and `latest/`), and you upload that folder with your own
tool. `--reference` leaves out the files that have a `url`. The kit is lighter and `omk` fetches
them from their source, so it stops working if the source goes away.

What `omk build` finds about licenses is listed at the end for you to check, and does not stop it.
You publish the kit, so you answer for having the right to redistribute its files and for meeting
their licenses. The checks help you find what is missing and are not legal advice.

Apps can drive `omk` with `--json`: one JSON event per line, described in
[cli-json.md](cli-json.md). Kit authors fill in every hash with `omk hash <kit>`. To build your own
client, the specification has a step-by-step section:
[§9](../spec/omk-0.1.md#9-implementing-a-client).

At every start `omk` checks whether a newer release of `omk` exists and, if so, says how to update;
it never updates itself and sends nothing about you or your machine. `OMK_NO_UPDATE_CHECK=1` turns
it off.

`omk` knows no engine by name: what to unpack, how to start it and how to talk to it is in the
kit's manifest. Native engines and Python engines are described the same way.
