// Command gonapi compiles importable Go packages to Node-API modules.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/mkusaka/gonapi/internal/build"
	"github.com/mkusaka/gonapi/internal/toolchain"
)

const help = `gonapi <command> [flags]
  new DIR | init       scaffold a Go and Node project or configure this directory
  build | gen | dev    compile, emit wrappers only, or rebuild on changes
  pack                 emit main and per-target npm packages (host or configured targets)
  test | explain       test Go and built JS, or print the API
  doctor | version     check development readiness or show version
  toolchain install    fetch and verify the managed Zig compiler
  clean                remove an unchanged gonapi output directory
Start with gonapi new hello. Use -h after a command for flags.`

// releaseVersion is set by versioned CLI archive builds.
var releaseVersion string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		if !errors.Is(err, errDoctorFailed) {
			fmt.Fprintln(os.Stderr, "gonapi:", err)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Println(help)
		return nil
	}
	cmd := args[0]
	switch cmd {
	case "-h", "--help", "help":
		fmt.Println(help)
		return nil
	case "version", "--version":
		if len(args) != 1 {
			return errors.New("version takes no arguments")
		}
		v := "development"
		if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
			v = bi.Main.Version
		}
		fmt.Println("gonapi", or(releaseVersion, v), runtime.Version())
		return nil
	case "new", "init":
		return scaffold(ctx, cmd, args[1:])
	case "toolchain":
		if len(args) != 2 || args[1] != "install" {
			return errors.New("use toolchain install")
		}
		fmt.Fprintln(os.Stderr, "gonapi: preparing managed Zig "+toolchain.ZigVersion)
		z, err := toolchain.Zig(ctx, false)
		if err != nil {
			return err
		}
		out, err := probeCommand(ctx, "", nil, z, "version")
		if err != nil {
			return fmt.Errorf("Zig version probe failed; inspect the managed cache or GONAPI_ZIG: %w", err)
		}
		v := strings.TrimSpace(string(out))
		if os.Getenv("GONAPI_ZIG") == "" && v != toolchain.ZigVersion {
			return errors.New("managed Zig version does not match the pinned version; inspect and reinstall the cached distribution")
		}
		if os.Getenv("GONAPI_ZIG") != "" {
			fmt.Fprintln(os.Stderr, "gonapi: using external GONAPI_ZIG; managed checksum verification does not apply")
		}
		fmt.Println("Zig ready")
		return nil
	case "build", "gen", "dev", "pack", "test", "explain", "clean", "doctor":
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	spec, err := parseOptions(cmd, args[1:], cwd)
	if err != nil {
		if cmd == "doctor" && doctorJSONRequested(args[1:]) && !errors.Is(err, flag.ErrHelp) {
			report := newDoctorReport()
			report.add("config", "error", "", "Configuration or command options are invalid.", "Run gonapi doctor without -json to inspect the error.")
			return renderDoctor(report, true)
		}
		return err
	}
	switch cmd {
	case "clean":
		return build.Clean(spec.build.Out)
	case "doctor":
		return doctor(ctx, spec)
	case "explain":
		p, _, err := spec.build.ForTargets(spec.targets).Load(ctx, spec.targets[0])
		if err != nil {
			return err
		}
		fmt.Print(p.DTS())
		return nil
	case "dev":
		return watch(ctx, cwd, args[1:], spec)
	case "test":
		if err := runGoTests(ctx, spec); err != nil {
			return err
		}
	}

	if err := buildNow(ctx, cmd, spec); err != nil {
		return err
	}
	if cmd == "test" {
		c := exec.CommandContext(ctx, "node", append([]string{"--test"}, spec.nodeArgs...)...)
		c.Dir = spec.nodeDir
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		return c.Run()
	}
	return nil
}

func buildNow(ctx context.Context, cmd string, spec commandOptions) error {
	if !spec.quiet {
		spec.build.Progress = printProgress
	}
	return spec.build.Run(ctx, spec.targets, cmd == "gen", cmd == "pack" || spec.all)
}

func printProgress(stage, target string) {
	if target != "" {
		fmt.Fprintf(os.Stderr, "gonapi: %s %s\n", stage, target)
	} else {
		fmt.Fprintln(os.Stderr, "gonapi:", stage)
	}
}

func runGoTests(ctx context.Context, spec commandOptions) error {
	t := spec.targets[0]
	if t.OS != runtime.GOOS || t.Arch != runtime.GOARCH {
		return errors.New("test requires the host target")
	}
	env, err := spec.build.ForTargets(spec.targets).Env(ctx, t)
	if err != nil {
		return err
	}
	args := []string{"test"}
	if len(spec.build.Tags) > 0 {
		args = append(args, "-tags="+strings.Join(spec.build.Tags, ","))
	}
	args = append(args, spec.goArgs...)
	args = append(args, "./...")
	c := exec.CommandContext(ctx, "go", args...)
	c.Env = append(os.Environ(), env...)
	c.Dir = spec.build.Source
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}
