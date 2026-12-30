// Command gonapi compiles importable Go packages to Node-API modules.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/mkusaka/gonapi/internal/build"
	"github.com/mkusaka/gonapi/internal/toolchain"
	"github.com/pelletier/go-toml/v2"
)

const help = `gonapi <command> [flags]
  new DIR | init       scaffold a Go package or configure this directory
  build | gen | dev    compile, emit wrappers only, or rebuild on changes
  pack                 emit main and per-target npm packages
  test | explain       test Go and built JS, or print the API
  doctor | version     show host tools or version
  toolchain install    fetch and verify the managed Zig compiler
  clean                remove an unchanged gonapi output directory
Use -h after a build command for flags.`

type config struct {
	Package struct{ Name, Source, Version, Import string }
	Build   struct {
		Compiler      string
		Targets, Tags []string
		NAPI          int `toml:"napi_version"`
	}
	Exports struct{ Include []string }
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "gonapi:", err)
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
	case "version":
		v := "development"
		if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
			v = bi.Main.Version
		}
		fmt.Println("gonapi", v, runtime.Version())
		return nil
	case "new", "init":
		return scaffold(cmd, args[1:])
	case "toolchain":
		if len(args) != 2 || args[1] != "install" {
			return errors.New("use toolchain install")
		}
		if _, err := toolchain.Zig(ctx, false); err != nil {
			return err
		}
		fmt.Println("Zig ready")
		return nil
	case "doctor":
		fmt.Println("host", toolchain.Host(), "CLI", runtime.Version(), "managed Zig", toolchain.ZigVersion)
		for _, tool := range []string{"go", "node", "gcc", "clang", "zig", "tar"} {
			_, e := exec.LookPath(tool)
			fmt.Println(tool, e == nil)
		}
		return nil
	case "build", "gen", "dev", "pack", "test", "explain", "clean":
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
	var cfg config
	if data, err := os.ReadFile("gonapi.toml"); err == nil {
		if err = toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&cfg); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if cfg.Build.NAPI != 0 && cfg.Build.NAPI != 8 {
		return errors.New("only Node-API 8 is supported")
	}
	var o build.Options
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.StringVar(&o.Source, "source", or(cfg.Package.Source, "."), "Go module or package directory")
	flags.StringVar(&o.Import, "import", cfg.Package.Import, "import path from the source module")
	flags.StringVar(&o.Meta.Name, "name", cfg.Package.Name, "npm package name")
	flags.StringVar(&o.Meta.Version, "version", cfg.Package.Version, "npm version")
	flags.StringVar(&o.Compiler, "compiler", or(cfg.Build.Compiler, "auto"), "auto, zig or system")
	flags.BoolVar(&o.Offline, "offline", false, "disable managed downloads and Go module fetching")
	flags.BoolVar(&o.Debug, "debug", false, "keep debugging symbols")
	flags.BoolVar(&o.Emit, "emit-c", false, "also write generated sources")
	out := "dist"
	if cmd == "pack" {
		out = "npm"
	}
	flags.StringVar(&o.Out, "out", out, "dedicated output directory")
	target := flags.String("target", "", "target ID, or comma-separated targets for pack")
	tags := flags.String("tags", strings.Join(cfg.Build.Tags, ","), "comma-separated Go build tags")
	include := flags.String("include", strings.Join(cfg.Exports.Include, ","), "Go declarations to expose")
	all := flags.Bool("all", false, "package every configured target")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return errors.New("unexpected arguments")
	}
	if cmd == "clean" {
		return build.Clean(o.Out)
	}
	if *all && cmd != "build" && cmd != "pack" && cmd != "gen" {
		return fmt.Errorf("%s requires one target", cmd)
	}
	var err error
	if o.Tags, err = splitList("tags", *tags); err != nil {
		return err
	}
	if o.Include, err = splitList("include", *include); err != nil {
		return err
	}
	ids := []string{toolchain.Host()}
	if *target != "" {
		ids = strings.Split(*target, ",")
	}
	if *all || cmd == "pack" && *target == "" {
		if *target != "" {
			return errors.New("choose -target or -all")
		}
		if len(cfg.Build.Targets) > 0 {
			ids = cfg.Build.Targets
		} else if *all {
			ids = []string{"linux-x64-gnu", "linux-arm64-gnu", "darwin-arm64", "win32-x64"}
		}
	}
	targets := []toolchain.Target{}
	seen := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			return errors.New("empty target")
		}
		t, err := toolchain.Parse(strings.TrimSpace(id))
		if err != nil {
			return err
		}
		if seen[t.ID] {
			return fmt.Errorf("duplicate target %s", t.ID)
		}
		seen[t.ID] = true
		targets = append(targets, t)
	}
	if len(targets) > 1 && cmd != "pack" && !*all {
		return errors.New("multiple targets require pack or -all")
	}
	if cmd == "explain" {
		p, _, err := o.Load(ctx, targets[0])
		if err != nil {
			return err
		}
		fmt.Print(p.DTS())
		return nil
	}
	buildNow := func() error { return o.Run(ctx, targets, cmd == "gen", cmd == "pack" || *all) }
	if cmd == "dev" {
		return watch(ctx, o.Source, buildNow)
	}
	if cmd == "test" {
		t := targets[0]
		if t.OS != runtime.GOOS || t.Arch != runtime.GOARCH {
			return errors.New("test requires the host target")
		}
		env, err := o.Env(ctx, t)
		if err != nil {
			return err
		}
		args := []string{"test"}
		if len(o.Tags) > 0 {
			args = append(args, "-tags="+strings.Join(o.Tags, ","))
		}
		c := exec.CommandContext(ctx, "go", append(args, "./...")...)
		c.Env = append(os.Environ(), env...)
		c.Dir = o.Source
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			return err
		}
	}
	if err := buildNow(); err != nil {
		return err
	}
	if cmd == "test" {
		c := exec.CommandContext(ctx, "node", "--test")
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		return c.Run()
	}
	return nil
}

func splitList(flag, value string) ([]string, error) {
	if value == "" {
		return nil, nil
	}
	parts := strings.Split(value, ",")
	for i, s := range parts {
		parts[i] = strings.TrimSpace(s)
		if parts[i] == "" {
			return nil, fmt.Errorf("empty entry in -%s", flag)
		}
	}
	return parts, nil
}

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
func scaffold(cmd string, args []string) error {
	dir := "."
	if cmd == "new" {
		if len(args) != 1 {
			return errors.New("use new DIR")
		}
		dir = args[0]
		if err := os.Mkdir(dir, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/addon\n\ngo 1.27.5\n"), 0644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "addon.go"), []byte("package addon\n\n//napi:export\nfunc Add(a, b float64) float64 { return a + b }\n"), 0644); err != nil {
			return err
		}
	} else if len(args) != 0 {
		return errors.New("init takes no arguments")
	}
	f, err := os.OpenFile(filepath.Join(dir, "gonapi.toml"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = f.WriteString("[package]\nsource = \".\"\nversion = \"0.1.0\"\n\n[build]\ncompiler = \"auto\"\n")
	return errors.Join(err, f.Close())
}
func watch(ctx context.Context, dir string, buildNow func() error) error {
	var last string
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		var key strings.Builder
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.IsDir() {
				if p != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "generated") {
					return fs.SkipDir
				}
				return nil
			}
			if filepath.Ext(p) == ".go" || d.Name() == "go.mod" || d.Name() == "go.sum" {
				st, e := d.Info()
				if e != nil {
					return e
				}
				fmt.Fprintln(&key, p, st.ModTime(), st.Size())
			}
			return nil
		})
		if err != nil {
			return err
		}
		if next := key.String(); next != last {
			last = next
			if err := buildNow(); err != nil {
				fmt.Fprintln(os.Stderr, err)
			} else {
				fmt.Println("rebuilt")
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
