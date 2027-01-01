package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkusaka/gonapi/internal/build"
	"github.com/mkusaka/gonapi/internal/toolchain"
	"github.com/pelletier/go-toml/v2"
)

type config struct {
	Package struct {
		Name, Source, Version, Import              string
		Description, License, Repository, Homepage string
		Author                                     string
		LicenseFile                                string `toml:"license_file"`
	}
	Build struct {
		Compiler, Out string
		Targets, Tags []string
		NAPI          int `toml:"napi_version"`
		Jobs          int
		Offline       bool
		Cache         bool
		Debug         bool
		Emit          bool `toml:"emit_c"`
	}
	Exports struct{ Include []string }
	Pack    struct{ Out string }
	Test    struct {
		NodeDir  string   `toml:"node_dir"`
		NodeArgs []string `toml:"node_args"`
		GoArgs   []string `toml:"go_args"`
	}
	Dev struct {
		Watch      []string
		IntervalMS int `toml:"interval_ms"`
	}
}

type commandOptions struct {
	build      build.Options
	config     string
	configHash [sha256.Size]byte
	root       string
	targets    []toolchain.Target
	all        bool

	nodeDir  string
	nodeArgs []string
	goArgs   []string
	interval time.Duration
	watch    []string

	json  bool
	check bool
	quiet bool
}

// Before loading configuration we need to recognize -config and help. Skip
// values of all string/integer flags so a literal test argument cannot be
// mistaken for a gonapi option. The real flag parser validates unknown flags.
func optionTakesValue(arg string) bool {
	if !strings.HasPrefix(arg, "-") {
		return false
	}
	name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
	switch name {
	case "config", "source", "import", "name", "version", "description", "license",
		"repository", "homepage", "author", "license-file", "compiler", "jobs", "out",
		"target", "tags", "include", "node-dir", "node-arg", "go-arg":
		return true
	default:
		return false
	}
}

func helpRequested(args []string) bool {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--":
			return false
		case "-h", "--help", "-help", "--h":
			return true
		}
		if optionTakesValue(args[i]) {
			i++
		}
	}
	return false
}

// Read the nearest configuration, or an explicit file relative to the caller.
// A configured path is relative to the configuration directory; a path flag
// supplied on the command line is relative to the caller's working directory.
func findConfig(cwd string, args []string) (string, error) {
	var selected string
	for i := 0; i < len(args); i++ {
		// Skip values of other non-boolean flags. An argument supplied as
		// a Node test option must not accidentally select a gonapi config.
		raw := args[i]
		if raw == "--" {
			break
		}
		if !strings.HasPrefix(raw, "-") {
			continue
		}
		a := strings.TrimPrefix(strings.TrimPrefix(raw, "-"), "-")
		if a != "config" && !strings.HasPrefix(a, "config=") {
			if optionTakesValue(raw) {
				i++
			}
			continue
		}
		if selected != "" {
			return "", errors.New("duplicate -config")
		}
		if a == "config" {
			i++
			if i == len(args) {
				return "", errors.New("-config requires a file")
			}
			selected = args[i]
		} else {
			selected = strings.TrimPrefix(a, "config=")
		}
		if selected == "" {
			return "", errors.New("-config requires a file")
		}
	}
	if selected != "" {
		return absoluteFrom(cwd, selected), nil
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		file := filepath.Join(dir, "gonapi.toml")
		if _, err := os.Stat(file); err == nil {
			return file, nil
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("find gonapi.toml: %w", err)
		}
		if filepath.Dir(dir) == dir {
			return "", nil
		}
	}
}

func absoluteFrom(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}

type repeated []string

func (s *repeated) String() string { return strings.Join(*s, ", ") }
func (s *repeated) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func parseOptions(cmd string, args []string, cwd string) (commandOptions, error) {
	var spec commandOptions
	spec.root = cwd
	var file string
	var err error
	if helpRequested(args) {
		// Help remains available even if the project's config is malformed.
		args = []string{"-h"}
	} else {
		file, err = findConfig(cwd, args)
		if err != nil {
			return spec, err
		}
	}
	spec.config = file
	var cfg config
	if file != "" {
		spec.root = filepath.Dir(file)
		data, err := os.ReadFile(file)
		if err != nil {
			return spec, fmt.Errorf("read configuration: %w", err)
		}
		spec.configHash = sha256.Sum256(data)
		if err = toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&cfg); err != nil {
			return spec, fmt.Errorf("invalid configuration: %w", err)
		}
	}
	if cfg.Build.NAPI != 0 && cfg.Build.NAPI != 8 {
		return spec, errors.New("only Node-API 8 is supported")
	}

	o := &spec.build
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.String("config", file, "configuration file (default: nearest gonapi.toml)")
	flags.StringVar(&o.Source, "source", absoluteFrom(spec.root, or(cfg.Package.Source, ".")), "Go module or package directory")
	flags.StringVar(&o.Import, "import", cfg.Package.Import, "import path from the source module")
	flags.StringVar(&o.Meta.Name, "name", cfg.Package.Name, "npm package name")
	flags.StringVar(&o.Meta.Version, "version", cfg.Package.Version, "npm version")
	flags.StringVar(&o.Meta.Description, "description", cfg.Package.Description, "npm package description")
	flags.StringVar(&o.Meta.License, "license", cfg.Package.License, "npm package license")
	licenseFile := cfg.Package.LicenseFile
	if licenseFile != "" {
		licenseFile = absoluteFrom(spec.root, licenseFile)
	}
	flags.StringVar(&o.LicenseFile, "license-file", licenseFile, "application license file to include as LICENSE")
	flags.StringVar(&o.Meta.Repository, "repository", cfg.Package.Repository, "npm package repository URL")
	flags.StringVar(&o.Meta.Homepage, "homepage", cfg.Package.Homepage, "npm package homepage URL")
	flags.StringVar(&o.Meta.Author, "author", cfg.Package.Author, "npm package author")
	flags.StringVar(&o.Compiler, "compiler", or(cfg.Build.Compiler, "auto"), "auto, zig or system")
	flags.BoolVar(&o.Offline, "offline", cfg.Build.Offline, "disable managed downloads and Go module fetching")
	flags.BoolVar(&o.Cache, "cache", cfg.Build.Cache, "reuse unchanged managed Zig outputs for eligible pure Go dependency graphs")
	flags.BoolVar(&o.Debug, "debug", cfg.Build.Debug, "keep debugging symbols")
	flags.BoolVar(&o.Emit, "emit-c", cfg.Build.Emit, "also write generated sources")
	flags.IntVar(&o.Jobs, "jobs", cfg.Build.Jobs, "parallel target jobs (0: bounded automatic)")
	flags.BoolVar(&spec.quiet, "quiet", false, "suppress progress output")
	out := or(cfg.Build.Out, "dist")
	if cmd == "pack" {
		out = or(cfg.Pack.Out, "npm")
	}
	flags.StringVar(&o.Out, "out", absoluteFrom(spec.root, out), "dedicated output directory")
	target := flags.String("target", "", "target ID, or comma-separated targets for pack")
	tags := flags.String("tags", strings.Join(cfg.Build.Tags, ","), "comma-separated Go build tags")
	include := flags.String("include", strings.Join(cfg.Exports.Include, ","), "Go declarations to expose")
	flags.BoolVar(&spec.all, "all", false, "package every configured target")

	if cmd == "doctor" {
		flags.BoolVar(&spec.json, "json", false, "write machine-readable diagnostics")
		flags.BoolVar(&spec.check, "check", false, "build and link a temporary addon as a readiness probe")
	}
	var nodeArgs, goArgs repeated
	if cmd == "test" {
		flags.StringVar(&spec.nodeDir, "node-dir", absoluteFrom(spec.root, or(cfg.Test.NodeDir, ".")), "Node test working directory")
		flags.Var(&nodeArgs, "node-arg", "additional Node test argument (repeatable)")
		flags.Var(&goArgs, "go-arg", "additional Go test argument (repeatable)")
	}
	if err := flags.Parse(args); err != nil {
		return spec, err
	}
	if flags.NArg() > 0 {
		return spec, errors.New("unexpected arguments")
	}
	o.Source = absoluteFrom(cwd, o.Source)
	if o.LicenseFile != "" {
		o.LicenseFile = absoluteFrom(cwd, o.LicenseFile)
	}
	o.Out = absoluteFrom(cwd, o.Out)
	if spec.nodeDir != "" {
		spec.nodeDir = absoluteFrom(cwd, spec.nodeDir)
	}
	spec.nodeArgs = append(append([]string{}, cfg.Test.NodeArgs...), nodeArgs...)
	spec.goArgs = append(append([]string{}, cfg.Test.GoArgs...), goArgs...)
	for _, dir := range cfg.Dev.Watch {
		if dir == "" {
			return spec, errors.New("empty entry in dev.watch")
		}
		spec.watch = append(spec.watch, absoluteFrom(spec.root, dir))
	}
	ms := cfg.Dev.IntervalMS
	if ms == 0 {
		ms = 500
	}
	if ms < 100 || ms > 60_000 {
		return spec, errors.New("dev.interval_ms must be between 100 and 60000")
	}
	spec.interval = time.Duration(ms) * time.Millisecond
	if o.Jobs < 0 {
		return spec, errors.New("jobs must be nonnegative")
	}
	if cmd == "clean" {
		return spec, nil
	}
	if spec.all && cmd != "build" && cmd != "pack" && cmd != "gen" && cmd != "doctor" {
		return spec, fmt.Errorf("%s requires one target", cmd)
	}
	if o.Tags, err = splitList("tags", *tags); err != nil {
		return spec, err
	}
	if o.Include, err = splitList("include", *include); err != nil {
		return spec, err
	}
	ids := []string{toolchain.Host()}
	if *target != "" {
		ids = strings.Split(*target, ",")
	}
	if spec.all || cmd == "pack" && *target == "" {
		if *target != "" {
			return spec, errors.New("choose -target or -all")
		}
		if len(cfg.Build.Targets) > 0 {
			ids = cfg.Build.Targets
		} else if spec.all {
			ids = []string{"linux-x64-gnu", "linux-arm64-gnu", "darwin-arm64", "win32-x64"}
		}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			return spec, errors.New("empty target")
		}
		t, err := toolchain.Parse(strings.TrimSpace(id))
		if err != nil {
			return spec, err
		}
		if seen[t.ID] {
			return spec, fmt.Errorf("duplicate target %s", t.ID)
		}
		seen[t.ID] = true
		spec.targets = append(spec.targets, t)
	}
	if cmd == "doctor" && (spec.all || len(spec.targets) > 1) {
		explicitOut := false
		flags.Visit(func(f *flag.Flag) { explicitOut = explicitOut || f.Name == "out" })
		if !explicitOut {
			o.Out = absoluteFrom(spec.root, or(cfg.Pack.Out, "npm"))
		}
	}
	if len(spec.targets) > 1 && cmd != "pack" && cmd != "doctor" && !spec.all {
		return spec, errors.New("multiple targets require pack or -all")
	}
	return spec, nil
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
