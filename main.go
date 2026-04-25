// scroll — a terminal markdown viewer. This binary is being built
// incrementally alongside sesh; long-term it will live in its own repo.
//
// Current capabilities: static render (--static) of a markdown file.
// Interactive viewer, tables, navigation, config loading, and theming
// land in subsequent tranches.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/rynobey/scroll/cmd"
)

func main() {
	var (
		staticMode = flag.Bool("static", false, "render and print, don't launch viewer")
		width      = flag.Int("width", 0, "force content width (default: terminal width)")
		configPath = flag.String("config", "", "theme config file (default: ~/.config/scroll/config.toml)")
		themeName  = flag.String("theme", "", "built-in theme: default | compact | minimal")
		debugDump  = flag.Bool("debug-dump", false, "dump canvas rows with line numbers (no styles)")
		printTheme = flag.Bool("print-theme", false, "dump the effective theme as TOML and exit")
	)
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: scroll [flags] <file.md>")
		fmt.Fprintln(os.Stderr, "       scroll [flags] -      (read stdin)")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Flags:")
		flag.VisitAll(func(f *flag.Flag) {
			name, usage := flag.UnquoteUsage(f)
			if name == "" {
				fmt.Fprintf(os.Stderr, "  --%s\n    \t%s\n", f.Name, usage)
			} else {
				fmt.Fprintf(os.Stderr, "  --%s %s\n    \t%s\n", f.Name, name, usage)
			}
		})
	}
	flag.Parse()

	if *printTheme {
		// --print-theme doesn't require a file argument; resolve the
		// effective theme and dump it as TOML.
		if err := cmd.RunPrintTheme(*themeName, *configPath, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "scroll:", err)
			os.Exit(1)
		}
		return
	}

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	path := flag.Arg(0)

	if *debugDump {
		if err := cmd.RunDebugDump(path, *width, *themeName, *configPath, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "scroll:", err)
			os.Exit(1)
		}
		return
	}

	if *staticMode {
		if err := cmd.RunStatic(path, *width, *themeName, *configPath, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "scroll:", err)
			os.Exit(1)
		}
		return
	}

	if err := cmd.RunInteractive(path, *themeName, *configPath); err != nil {
		fmt.Fprintln(os.Stderr, "scroll:", err)
		os.Exit(1)
	}
}
