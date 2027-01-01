// Package build ties target-specific package loading to native generation.
package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/mkusaka/gonapi/internal/codegen"
	"github.com/mkusaka/gonapi/internal/compiler"
	"github.com/mkusaka/gonapi/internal/pack"
	"github.com/mkusaka/gonapi/internal/toolchain"
)

type Options struct {
	Source, Import, Out, Compiler string
	Include, Tags                 []string
	Offline, Debug, Emit          bool
	Meta                          pack.Meta
	Jobs                          int
	// Progress is optional and is called serially with a stage and target ID.
	Progress func(stage, target string)
}

// Env keeps Go tests, type discovery, and native compilation on the same target.
func (o Options) Env(ctx context.Context, t toolchain.Target) ([]string, error) {
	env, err := t.Env(ctx, o.Compiler, o.Offline)
	if err != nil {
		return nil, err
	}
	if o.Offline {
		env = append(env, "GOPROXY=off", "GONOPROXY=none", "GOTOOLCHAIN=local")
	}
	return env, nil
}

func (o Options) Load(ctx context.Context, t toolchain.Target) (*compiler.Package, []string, error) {
	env, err := o.Env(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	p, err := compiler.LoadWithContext(ctx, o.Source, compiler.Options{ImportPath: o.Import, Include: o.Include, Tags: o.Tags, Env: env})
	return p, env, err
}

// reserveOutput serializes builds and cleanup of the same pathname. Its
// deterministic location makes an interrupted replacement recoverable.
func reserveOutput(out string) (string, string, error) {
	out, err := filepath.Abs(out)
	if err != nil {
		return "", "", err
	}
	parent := filepath.Dir(out)
	if out == parent {
		return "", "", errors.New("choose a dedicated output directory")
	}
	if err = os.MkdirAll(parent, 0755); err != nil {
		return "", "", err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", "", err
	}
	out = filepath.Join(parent, filepath.Base(out))
	lock := out + ".gonapi-lock"
	if err := os.Mkdir(lock, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", "", errors.New("output is reserved: wait for the active command or inspect the .gonapi-lock directory")
		}
		return "", "", err
	}
	return out, lock, nil
}

// Snapshot publishes a completed artifact set. Only replace directories whose
// files match the last manifest; never recursively clean user-supplied paths.
// Between renames, previous is retained in the reservation directory for
// recovery after an interruption.
func Snapshot(out string, write func(string) error) (retErr error) {
	out, lock, err := reserveOutput(out)
	if err != nil {
		return err
	}
	defer func() {
		// A nonempty lock intentionally survives failed rollback or process
		// interruption. Do not recursively remove a recoverable set.
		if err := os.Remove(lock); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release output reservation: %w", err))
		}
	}()
	if _, err := os.Lstat(out); err == nil {
		if !owned(out) {
			return errors.New("output contains unmanaged or modified files; choose a new -out directory")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(out), ".gonapi-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = write(stage); err != nil {
		return err
	}
	if err = seal(stage); err != nil {
		return err
	}
	if err = os.Chmod(stage, 0755); err != nil {
		return err
	}
	if _, err = os.Lstat(out); errors.Is(err, os.ErrNotExist) {
		return os.Rename(stage, out)
	} else if err != nil {
		return err
	}
	if !owned(out) {
		return errors.New("output contains unmanaged or modified files; choose a new -out directory")
	}
	backup := filepath.Join(lock, "previous")
	if err = os.Rename(out, backup); err != nil {
		return err
	}
	if err = os.Rename(stage, out); err != nil {
		return errors.Join(err, os.Rename(backup, out))
	}
	return os.RemoveAll(backup)
}

// boundedTargets runs disjoint target work and drains workers before returning
// so the enclosing snapshot can safely discard its staging directory.
func boundedTargets(ctx context.Context, count, jobs int, run func(context.Context, int) error) error {
	if jobs < 0 {
		return errors.New("jobs must be nonnegative")
	}
	if jobs == 0 {
		jobs = max(1, min(2, runtime.GOMAXPROCS(0)/2))
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(count, jobs) {
		workers.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= count {
					return
				}
				if err := run(ctx, i); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
	workers.Wait()
	return context.Cause(ctx)
}

func (o Options) Run(ctx context.Context, targets []toolchain.Target, genOnly, split bool) error {
	if len(targets) == 0 {
		return errors.New("no build targets")
	}
	if !split && len(targets) != 1 {
		return errors.New("multiple targets require pack")
	}
	if o.Jobs < 0 {
		return errors.New("jobs must be nonnegative")
	}
	if o.Source == "" {
		o.Source = "."
	}
	seen := map[string]bool{}
	for _, t := range targets {
		if seen[t.ID] {
			return fmt.Errorf("duplicate target %s", t.ID)
		}
		seen[t.ID] = true
	}
	var progressMu sync.Mutex
	progress := func(stage, target string) {
		if o.Progress != nil {
			progressMu.Lock()
			defer progressMu.Unlock()
			o.Progress(stage, target)
		}
	}
	err := Snapshot(o.Out, func(stage string) error {
		// Resolve environments first so the managed compiler is installed
		// once before the parallel target workers use its cache.
		envs := make([][]string, len(targets))
		for i, t := range targets {
			progress("prepare", t.ID)
			env, err := o.Env(ctx, t)
			if err != nil {
				return fmt.Errorf("%s: %w", t.ID, err)
			}
			envs[i] = env
		}
		packages := make([]*compiler.Package, len(targets))
		err := boundedTargets(ctx, len(targets), o.Jobs, func(ctx context.Context, i int) error {
			t, env := targets[i], envs[i]
			progress("generate", t.ID)
			p, err := compiler.LoadWithContext(ctx, o.Source, compiler.Options{ImportPath: o.Import, Include: o.Include, Tags: o.Tags, Env: env})
			if err != nil {
				return fmt.Errorf("%s: %w", t.ID, err)
			}
			packages[i] = p
			files, err := codegen.Generate(p)
			if err != nil {
				return fmt.Errorf("%s: %w", t.ID, err)
			}
			dir := stage
			if split {
				dir = filepath.Join(stage, t.ID)
				if err := os.MkdirAll(dir, 0755); err != nil {
					return err
				}
			}
			if genOnly || o.Emit {
				if err := pack.Write(filepath.Join(dir, "generated"), files); err != nil {
					return err
				}
			}
			if !genOnly {
				progress("compile", t.ID)
				if err := o.native(ctx, t.ID, env, files, dir); err != nil {
					return fmt.Errorf("%s: %w", t.ID, err)
				}
			}
			progress("done", t.ID)
			return nil
		})
		if err != nil {
			return err
		}
		first := packages[0]
		if o.Meta.Name == "" {
			o.Meta.Name = strings.ToLower(first.Name)
		}
		if o.Meta.Version == "" {
			o.Meta.Version = "0.0.0"
		}
		if err := o.Meta.Validate(); err != nil {
			return err
		}
		api := first.DTS()
		for i, t := range targets {
			if i != 0 && packages[i].DTS() != api {
				return fmt.Errorf("target %s has a different API", t.ID)
			}
			if split {
				if err := pack.Write(filepath.Join(stage, t.ID), pack.PlatformFiles(o.Meta, t)); err != nil {
					return err
				}
			}
		}
		root := stage
		if split {
			root = filepath.Join(stage, "main")
		} else {
			o.Meta = o.Meta.ForTarget(targets[0])
			targets = nil
		}
		js, err := pack.Files(first, o.Meta, targets)
		if err != nil {
			return err
		}
		if err := pack.Write(root, js); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		progress("finalize", "")
		return nil
	})
	if err == nil {
		progress("complete", "")
	}
	return err
}

// A random package directory becomes part of the import path in Go build
// metadata even with -trimpath. Reserve a stable name per target exclusively.
// A previous crash or a concurrent build must never cause directory reuse.
func reservePackage(source, target string) (string, error) {
	if target == "" || strings.ContainsAny(target, `/\:`) {
		return "", errors.New("invalid native build target")
	}
	dir := filepath.Join(source, ".gonapi-build-"+target)
	if err := os.Mkdir(dir, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("%s already exists: wait for the active build or inspect the directory", filepath.Base(dir))
		}
		return "", err
	}
	return dir, nil
}

// Zig parses -Wl options after regular compiler arguments. Keep the final
// COFF link stripped even when cgo supplies -g after Go's initial -s flag.
// A PDB generated from temporary object paths can vary between builds.
func releaseFlags(target string, env []string) string {
	const flags = "-ldflags=-s -w"
	if strings.HasPrefix(target, "win32-") {
		for _, setting := range env {
			if strings.HasPrefix(setting, `CC="`) && strings.Contains(setting, `" cc -target `) {
				return flags + " -extldflags=-Wl,--strip-all,-Brepro"
			}
		}
	}
	return flags
}

func (o Options) native(ctx context.Context, target string, env []string, files map[string][]byte, out string) error {
	tmp, err := reservePackage(o.Source, target)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err = pack.Write(tmp, files); err != nil {
		return err
	}
	// Keep cgo's generated header out of the npm artifact.
	dest := filepath.Join(tmp, "addon.node")
	dest, err = filepath.Abs(dest)
	if err != nil {
		return err
	}
	args := []string{"build", "-trimpath", "-buildvcs=false", "-buildmode=c-shared", "-o", dest}
	if !o.Debug {
		args = append(args, releaseFlags(target, env))
	}
	if len(o.Tags) > 0 {
		args = append(args, "-tags="+strings.Join(o.Tags, ","))
	}
	cmd := exec.CommandContext(ctx, "go", append(args, ".")...)
	cmd.Dir = tmp
	cmd.Env = append(os.Environ(), env...)
	var diag bytes.Buffer
	cmd.Stderr = &diag
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("build native module: %w\n%s", err, diag.String())
	}
	// Zig can supply ELF DWARF even when Go strips its own symbols. Use
	// the same toolchain for postprocessing, including on non-Linux hosts.
	if !o.Debug && strings.HasPrefix(target, "linux-") {
		for _, setting := range env {
			if strings.HasPrefix(setting, `CC="`) && strings.Contains(setting, `" cc -target `) {
				zig, _, _ := strings.Cut(strings.TrimPrefix(setting, `CC="`), `" cc -target `)
				stripped := dest + ".stripped"
				cmd := exec.CommandContext(ctx, zig, "objcopy", "--strip-debug", dest, stripped)
				if err := cmd.Run(); err != nil {
					return fmt.Errorf("strip Zig debug sections: %w", err)
				}
				dest = stripped
				break
			}
		}
	}
	b, err := os.ReadFile(dest)
	if err != nil {
		return err
	}
	if !o.Debug {
		if err := checkRelease(b, o.Source); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(out, "addon.node"), b, 0644)
}
