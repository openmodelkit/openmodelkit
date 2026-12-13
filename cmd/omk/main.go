// Command omk checks, verifies, runs and tests Open Model Kits.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/store"
	"github.com/openmodelkit/openmodelkit/internal/ui"
)

// Set at build time by the release pipeline.
var (
	version = "dev"
	commit  = ""
)

type command struct {
	name  string
	usage string
	about string
	run   func(ctx context.Context, args []string) error
}

var commands []command

func init() {
	commands = []command{
		{"info", "omk info <kit>", "show what a kit contains", cmdInfo},
		{"check", "omk check <kit>", "check whether this machine can run a kit", cmdCheck},
		{"verify", "omk verify <kit> [--source]", "check a kit's files (and, with --source, their origin)", cmdVerify},
		{"run", "omk run <kit>", "download it if needed, then chat with it in the terminal", cmdRun},
		{"test", "omk test <kit> [--name NAME]", "run the standard test and record the result", cmdTest},
		{"pull", "omk pull <user/kit>", "get a kit (also host/user/kit, a URL, or a folder)", cmdPull},
		{"list", "omk list", "list the kits you have pulled", cmdList},
		{"rm", "omk rm <kit>...", "remove pulled kits and the files no other kit uses", cmdRm},
		{"build", "omk build <folder> [-t org/kit]", "for kit authors: prepare a kit to publish (manifest, hashes, checks, test, card)", cmdBuild},
		{"push", "omk push <folder> [org/kit]", "for kit authors: publish a kit to Hugging Face (or --out a folder for any host)", cmdPush},
		{"hash", "omk hash <kit>", "for kit authors: compute every sha256 and size in omk.yaml", cmdHash},
		{"store", "omk store [ls|path|set|move|gc]", "show, relocate or clean the store of kits", cmdStore},
		{"version", "omk version", "print the version", cmdVersion},
	}
}

func main() {
	fetch.UserAgent = "omk/" + version

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(os.Args) < 2 || os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "help" {
		usage()
		return
	}
	name := os.Args[1]
	for _, c := range commands {
		if c.name == name {
			notice := startUpdateCheck(os.Args[2:])
			err := c.run(ctx, os.Args[2:])
			notice()
			if err != nil {
				if errors.Is(err, flag.ErrHelp) {
					os.Exit(0)
				}
				if errors.Is(err, context.Canceled) {
					if downloading {
						fmt.Fprintln(os.Stderr, "Stopped. Run the same command again to continue the download.")
					} else {
						fmt.Fprintln(os.Stderr, "Stopped.")
					}
					os.Exit(130)
				}
				var silent exitError
				if errors.As(err, &silent) {
					os.Exit(int(silent))
				}
				if jsonRequested(os.Args[2:]) {
					newUI(true).Error(errorCode(err), err.Error())
				} else {
					fmt.Fprintln(os.Stderr, "omk "+name+": "+err.Error())
				}
				os.Exit(1)
			}
			return
		}
	}
	fmt.Fprintf(os.Stderr, "omk: unknown command %q\n\n", name)
	usage()
	os.Exit(2)
}

// exitError ends omk with a code, its message already printed.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit %d", int(e)) }

func usage() {
	fmt.Println("omk — Open Model Kit " + version)
	fmt.Println()
	fmt.Println("Usage:")
	for _, c := range commands {
		fmt.Printf("  %-36s %s\n", c.usage, c.about)
	}
	fmt.Println()
	fmt.Println("<kit> is user/kit, a kit folder, or the name of a kit you have when it is unique.")
	fmt.Println("Every command's options: omk <command> --help. Apps: add --json.")
	fmt.Println("Specification: https://github.com/openmodelkit/openmodelkit")
}

// flags parses a command's flags, allowing them before or after the positional arguments.
func flags(name string, args []string, define func(fs *flag.FlagSet)) (*flag.FlagSet, []string, error) {
	fs := flag.NewFlagSet("omk "+name, flag.ContinueOnError)
	define(fs)
	var positional []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return nil, nil, err
		}
		rest = fs.Args()
		if len(rest) == 0 {
			break
		}
		positional = append(positional, rest[0])
		rest = rest[1:]
	}
	return fs, positional, nil
}

func openStore() (*store.Store, error) {
	return store.Default()
}

// loadKit resolves <kit>: a folder (or its omk.yaml), else a kit in the store, named by its full
// reference (org/kit, host/org/kit) or by its last part alone when that is not ambiguous.
func loadKit(s *store.Store, arg string) (*manifest.Kit, error) {
	if arg == "" {
		return nil, fmt.Errorf("which kit? Give a folder, a kit name (org/kit), or the name of a pulled kit")
	}
	if st, err := os.Stat(arg); err == nil {
		if st.IsDir() || filepath.Base(arg) == manifest.FileName {
			return manifest.Load(arg)
		}
	}

	kits := storeKits(s)
	if r, err := ref.Parse(arg); err == nil {
		want := filepath.ToSlash(r.StorePath())
		for _, k := range kits {
			if k == want {
				return manifest.Load(filepath.Join(s.Root, "kits", filepath.FromSlash(k)))
			}
		}
		return nil, failf("kit_not_found", "%s is not in the store: get it with omk pull %s", arg, r.Short())
	}

	var matches []string
	for _, k := range kits {
		if strings.EqualFold(path.Base(k), arg) {
			matches = append(matches, k)
		}
	}
	switch len(matches) {
	case 1:
		return manifest.Load(filepath.Join(s.Root, "kits", filepath.FromSlash(matches[0])))
	case 0:
		return nil, failf("kit_not_found", "%s: no kit there (not a folder with %s, nor a kit in the store)", arg, manifest.FileName)
	}
	return nil, failf("kit_ambiguous", "%s is ambiguous, the store has: %s — use the full name", arg, strings.Join(matches, ", "))
}

// storeKits lists the kits in the store, as paths relative to <store>/kits with "/".
func storeKits(s *store.Store) []string {
	root := filepath.Join(s.Root, "kits")
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if _, err := os.Stat(filepath.Join(p, manifest.FileName)); err == nil {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
			return filepath.SkipDir
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func one(positional []string, what string) (string, error) {
	switch len(positional) {
	case 0:
		return "", fmt.Errorf("missing %s", what)
	case 1:
		return positional[0], nil
	}
	return "", fmt.Errorf("expected one %s, got %d arguments", what, len(positional))
}

func newUI(jsonOut bool) *ui.UI {
	u := ui.New(jsonOut)
	u.Verbose = verboseRequested(os.Args[2:])
	return u
}

// verboseRequested says whether a command was asked to show every step.
func verboseRequested(args []string) bool {
	for _, a := range args {
		if a == "--verbose" || a == "-verbose" || a == "-v" {
			return true
		}
	}
	return os.Getenv("OMK_VERBOSE") != ""
}

// jsonRequested says whether a command was asked for --json output.
func jsonRequested(args []string) bool {
	for _, a := range args {
		if a == "--json" || a == "-json" {
			return true
		}
	}
	return false
}
