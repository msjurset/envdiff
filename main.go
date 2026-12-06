package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/msjurset/envdiff/internal/snap"
)

var version = "0.1.0"

type cliFlags struct {
	jsonOut    bool
	noTools    bool
	completion string
	showVer    bool
	showHelp   bool
	positional []string
}

type palette struct {
	enabled bool
}

func (p palette) wrap(code, s string) string {
	if !p.enabled {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func (p palette) green(s string) string  { return p.wrap("32", s) }
func (p palette) red(s string) string    { return p.wrap("31", s) }
func (p palette) yellow(s string) string { return p.wrap("33", s) }
func (p palette) bold(s string) string   { return p.wrap("1", s) }
func (p palette) dim(s string) string    { return p.wrap("2", s) }
func (p palette) cyan(s string) string   { return p.wrap("36", s) }

func main() {
	os.Exit(run(os.Args[1:], nil, os.Stdout, os.Stderr, isTerminal(os.Stdout)))
}

func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func parseArgs(args []string) (cliFlags, error) {
	var f cliFlags
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			f.positional = append(f.positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			f.positional = append(f.positional, arg)
			continue
		}
		trimmed := strings.TrimLeft(arg, "-")
		name, val, hasEq := strings.Cut(trimmed, "=")
		switch name {
		case "json":
			if hasEq {
				return f, fmt.Errorf("flag -%s does not take a value", name)
			}
			f.jsonOut = true
		case "no-tools":
			if hasEq {
				return f, fmt.Errorf("flag -%s does not take a value", name)
			}
			f.noTools = true
		case "version":
			if hasEq {
				return f, fmt.Errorf("flag -%s does not take a value", name)
			}
			f.showVer = true
		case "h", "help":
			if hasEq {
				return f, fmt.Errorf("flag -%s does not take a value", name)
			}
			f.showHelp = true
		case "completion":
			if hasEq {
				f.completion = val
			} else {
				if i+1 >= len(args) {
					return f, errors.New("flag -completion requires a shell name (zsh or bash)")
				}
				i++
				f.completion = args[i]
			}
		default:
			return f, fmt.Errorf("unknown flag %q", arg)
		}
	}
	return f, nil
}

func run(args []string, store *snap.Store, stdout, stderr io.Writer, isTTY bool) int {
	flags, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 2
	}

	if flags.showVer {
		fmt.Fprintf(stdout, "envdiff %s\n", version)
		return 0
	}
	if flags.showHelp {
		printUsage(stdout)
		return 0
	}
	if flags.completion != "" {
		return printCompletion(flags.completion, stdout, stderr)
	}

	if store == nil {
		store, err = snap.DefaultStore()
		if err != nil {
			fmt.Fprintf(stderr, "envdiff: %v\n", err)
			return 1
		}
	}

	pal := palette{enabled: isTTY && os.Getenv("NO_COLOR") == ""}
	ctx := context.Background()
	pos := flags.positional

	if len(pos) == 0 {
		return cmdDiffLive(ctx, store, "last", flags, pal, stdout, stderr)
	}

	switch pos[0] {
	case "save":
		name := "last"
		if len(pos) == 2 {
			name = pos[1]
		} else if len(pos) > 2 {
			fmt.Fprintln(stderr, "envdiff: usage: envdiff save [name]")
			return 2
		}
		return cmdSave(ctx, store, name, flags, pal, stdout, stderr)

	case "show":
		if len(pos) > 2 {
			fmt.Fprintln(stderr, "envdiff: usage: envdiff show [name]")
			return 2
		}
		name := ""
		if len(pos) == 2 {
			name = pos[1]
		}
		return cmdShow(ctx, store, name, flags, pal, stdout, stderr)

	case "list":
		if len(pos) > 1 {
			fmt.Fprintln(stderr, "envdiff: usage: envdiff list")
			return 2
		}
		return cmdList(store, flags, pal, stdout, stderr)

	case "rm":
		if len(pos) != 2 {
			fmt.Fprintln(stderr, "envdiff: usage: envdiff rm <name>")
			return 2
		}
		return cmdRemove(store, pos[1], flags, stdout, stderr)

	default:
		if len(pos) == 1 {
			return cmdDiffLive(ctx, store, pos[0], flags, pal, stdout, stderr)
		}
		if len(pos) == 2 {
			return cmdDiffSaved(store, pos[0], pos[1], flags, pal, stdout, stderr)
		}
		fmt.Fprintln(stderr, "envdiff: too many arguments (see envdiff -help)")
		return 2
	}
}

func cmdSave(ctx context.Context, store *snap.Store, name string, flags cliFlags, pal palette, stdout, stderr io.Writer) int {
	if err := snap.ValidateName(name); err != nil {
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 2
	}
	s := snap.Collect(ctx, snap.CollectOptions{
		Name:         name,
		IncludeTools: !flags.noTools,
	})
	if err := store.Save(s); err != nil {
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 1
	}
	if flags.jsonOut {
		return writeJSON(stdout, stderr, s)
	}
	fmt.Fprintf(stdout, "%s %q (%d env vars, %d PATH entries, %d tools)\n",
		pal.green("Saved snapshot"), s.Name, len(s.Env), len(s.Path), len(s.Tools))
	return 0
}

func cmdShow(ctx context.Context, store *snap.Store, name string, flags cliFlags, pal palette, stdout, stderr io.Writer) int {
	var (
		s   *snap.Snapshot
		err error
	)
	if name == "" {
		s = snap.Collect(ctx, snap.CollectOptions{
			Name:         "current",
			IncludeTools: !flags.noTools,
		})
	} else {
		s, err = store.Load(name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(stderr, "envdiff: snapshot %q not found\n", name)
				return 1
			}
			fmt.Fprintf(stderr, "envdiff: %v\n", err)
			return 1
		}
		if flags.noTools {
			s.Tools = nil
		}
	}

	if flags.jsonOut {
		return writeJSON(stdout, stderr, s)
	}
	renderSnapshot(stdout, s, pal)
	return 0
}

func cmdList(store *snap.Store, flags cliFlags, pal palette, stdout, stderr io.Writer) int {
	snaps, err := store.List()
	if err != nil {
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 1
	}
	if flags.jsonOut {
		return writeJSON(stdout, stderr, snaps)
	}
	if len(snaps) == 0 {
		fmt.Fprintln(stdout, pal.dim("No saved snapshots."))
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, pal.bold("NAME\tCREATED\tCWD\tENV\tPATH\tTOOLS"))
	for _, s := range snaps {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\n",
			s.Name,
			s.CreatedAt.Local().Format("2006-01-02 15:04:05"),
			s.CWD,
			len(s.Env),
			len(s.Path),
			len(s.Tools),
		)
	}
	_ = tw.Flush()
	return 0
}

func cmdRemove(store *snap.Store, name string, flags cliFlags, stdout, stderr io.Writer) int {
	if err := store.Remove(name); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stderr, "envdiff: snapshot %q not found\n", name)
			return 1
		}
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 1
	}
	if flags.jsonOut {
		return writeJSON(stdout, stderr, map[string]string{"removed": name})
	}
	fmt.Fprintf(stdout, "Removed snapshot %q\n", name)
	return 0
}

func cmdDiffLive(ctx context.Context, store *snap.Store, name string, flags cliFlags, pal palette, stdout, stderr io.Writer) int {
	base, err := store.Load(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if name == "last" {
				fmt.Fprintf(stderr, "envdiff: snapshot %q not found (run \"envdiff save\" first)\n", name)
			} else {
				fmt.Fprintf(stderr, "envdiff: snapshot %q not found\n", name)
			}
			return 1
		}
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 1
	}

	cur := snap.Collect(ctx, snap.CollectOptions{
		Name:         "current",
		IncludeTools: !flags.noTools,
	})
	if flags.noTools {
		base.Tools = nil
	}

	res := snap.Diff(base, cur)
	if flags.jsonOut {
		return writeJSON(stdout, stderr, res)
	}
	renderDiff(stdout, res, pal)
	return 0
}

func cmdDiffSaved(store *snap.Store, nameA, nameB string, flags cliFlags, pal palette, stdout, stderr io.Writer) int {
	a, err := store.Load(nameA)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stderr, "envdiff: snapshot %q not found\n", nameA)
			return 1
		}
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 1
	}
	b, err := store.Load(nameB)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stderr, "envdiff: snapshot %q not found\n", nameB)
			return 1
		}
		fmt.Fprintf(stderr, "envdiff: %v\n", err)
		return 1
	}
	if flags.noTools {
		a.Tools = nil
		b.Tools = nil
	}

	res := snap.Diff(a, b)
	if flags.jsonOut {
		return writeJSON(stdout, stderr, res)
	}
	renderDiff(stdout, res, pal)
	return 0
}

func writeJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "envdiff: encode json: %v\n", err)
		return 1
	}
	return 0
}

func renderSnapshot(w io.Writer, s *snap.Snapshot, pal palette) {
	fmt.Fprintf(w, "%s %s\n", pal.bold("Snapshot:"), s.Name)
	fmt.Fprintf(w, "  %s %s\n", pal.dim("Created:"), s.CreatedAt.Local().Format("2006-01-02 15:04:05 MST"))
	fmt.Fprintf(w, "  %s %s\n", pal.dim("CWD:    "), s.CWD)
	fmt.Fprintf(w, "  %s %s\n", pal.dim("Shell:  "), s.Shell)
	fmt.Fprintf(w, "  %s %s/%s\n", pal.dim("System: "), s.OS, s.Arch)

	if len(s.Tools) > 0 {
		fmt.Fprintf(w, "\n%s (%d)\n", pal.cyan("Tools"), len(s.Tools))
		names := sortedKeys(s.Tools)
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, name := range names {
			t := s.Tools[name]
			fmt.Fprintf(tw, "  %s\t%s\t%s\n", pal.bold(name), t.Version, pal.dim(t.Path))
		}
		_ = tw.Flush()
	}

	fmt.Fprintf(w, "\n%s (%d)\n", pal.cyan("PATH"), len(s.Path))
	for i, p := range s.Path {
		fmt.Fprintf(w, "  %2d. %s\n", i, p)
	}

	fmt.Fprintf(w, "\n%s (%d)\n", pal.cyan("Environment"), len(s.Env))
	keys := sortedKeys(s.Env)
	for _, k := range keys {
		fmt.Fprintf(w, "  %s=%s\n", k, s.Env[k])
	}
}

func renderDiff(w io.Writer, d *snap.DiffResult, pal palette) {
	fmt.Fprintf(w, "%s %s %s %s\n", pal.bold("Diff:"), d.FromName, pal.dim("->"), d.ToName)
	if !d.HasChanges() {
		fmt.Fprintln(w, pal.dim("No differences."))
		return
	}

	if d.CWD != nil || d.Shell != nil {
		fmt.Fprintf(w, "\n%s\n", pal.cyan("Context"))
		if d.CWD != nil {
			fmt.Fprintf(w, "  %s CWD: %s %s %s\n", pal.yellow("~"), d.CWD.From, pal.dim("->"), d.CWD.To)
		}
		if d.Shell != nil {
			fmt.Fprintf(w, "  %s SHELL: %s %s %s\n", pal.yellow("~"), d.Shell.From, pal.dim("->"), d.Shell.To)
		}
	}

	if len(d.Env.Added) > 0 || len(d.Env.Removed) > 0 || len(d.Env.Changed) > 0 {
		fmt.Fprintf(w, "\n%s\n", pal.cyan("Environment"))
		for _, k := range sortedKeys(d.Env.Added) {
			fmt.Fprintf(w, "  %s\n", pal.green(fmt.Sprintf("+ %s=%s", k, d.Env.Added[k])))
		}
		for _, k := range sortedKeys(d.Env.Removed) {
			fmt.Fprintf(w, "  %s\n", pal.red(fmt.Sprintf("- %s=%s", k, d.Env.Removed[k])))
		}
		for _, c := range d.Env.Changed {
			fmt.Fprintf(w, "  %s %s: %s %s %s\n", pal.yellow("~"), c.Key, c.From, pal.dim("->"), c.To)
		}
	}

	if len(d.Path.Added) > 0 || len(d.Path.Removed) > 0 || len(d.Path.Reordered) > 0 {
		fmt.Fprintf(w, "\n%s\n", pal.cyan("PATH"))
		for _, p := range d.Path.Added {
			fmt.Fprintf(w, "  %s\n", pal.green("+ "+p))
		}
		for _, p := range d.Path.Removed {
			fmt.Fprintf(w, "  %s\n", pal.red("- "+p))
		}
		for _, m := range d.Path.Reordered {
			fmt.Fprintf(w, "  %s %s %s\n", pal.yellow("~"), m.Entry, pal.dim(fmt.Sprintf("(index %d -> %d)", m.FromIndex, m.ToIndex)))
		}
	}

	if len(d.Tools.Added) > 0 || len(d.Tools.Removed) > 0 || len(d.Tools.Changed) > 0 {
		fmt.Fprintf(w, "\n%s\n", pal.cyan("Tools"))
		for _, name := range sortedKeys(d.Tools.Added) {
			t := d.Tools.Added[name]
			fmt.Fprintf(w, "  %s\n", pal.green(fmt.Sprintf("+ %s: %s (%s)", name, t.Version, t.Path)))
		}
		for _, name := range sortedKeys(d.Tools.Removed) {
			t := d.Tools.Removed[name]
			fmt.Fprintf(w, "  %s\n", pal.red(fmt.Sprintf("- %s: %s (%s)", name, t.Version, t.Path)))
		}
		for _, c := range d.Tools.Changed {
			fmt.Fprintf(w, "  %s %s: %s (%s) %s %s (%s)\n",
				pal.yellow("~"), c.Name,
				c.From.Version, c.From.Path,
				pal.dim("->"),
				c.To.Version, c.To.Path,
			)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `envdiff - capture and diff shell environments, PATH order, and runtime versions

Usage:
  envdiff [flags] save [name]       Save current snapshot (default name: last)
  envdiff [flags] [name]            Diff saved snapshot (default: last) vs current shell
  envdiff [flags] <snapA> <snapB>   Diff two saved snapshots
  envdiff [flags] show [name]       Show current live snapshot or a saved snapshot
  envdiff [flags] list              List all saved snapshots
  envdiff [flags] rm <name>         Delete a saved snapshot

Flags:
  -json                  Output structured JSON
  -no-tools              Skip tool version probes for faster env/PATH diff
  -completion <shell>    Print shell completion script (zsh or bash)
  -version               Print version and exit
  -h, -help              Show this help message
`)
}
