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
	"strings"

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
}

func (o Options) Load(ctx context.Context, t toolchain.Target) (*compiler.Package, []string, error) {
	env, err := t.Env(ctx, o.Compiler, o.Offline)
	if err != nil {
		return nil, nil, err
	}
	if o.Offline {
		env = append(env, "GOPROXY=off", "GOTOOLCHAIN=local")
	}
	p, err := compiler.LoadWith(o.Source, compiler.Options{ImportPath: o.Import, Include: o.Include, Tags: o.Tags, Env: env})
	return p, env, err
}

// Snapshot publishes a completed artifact set. Only replace directories whose
// files match the last manifest; never recursively clean user-supplied paths.
func Snapshot(out string, write func(string) error) error {
	out, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	parent := filepath.Dir(out)
	if out == parent {
		return errors.New("choose a dedicated output directory")
	}
	if err = os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".gonapi-stage-")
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
	backup := stage + ".old"
	if err = os.Rename(out, backup); err != nil {
		return err
	}
	if err = os.Rename(stage, out); err != nil {
		return errors.Join(err, os.Rename(backup, out))
	}
	return os.RemoveAll(backup)
}

func (o Options) Run(ctx context.Context, targets []toolchain.Target, genOnly, split bool) error {
	if len(targets) == 0 {
		return errors.New("no build targets")
	}
	if !split && len(targets) != 1 {
		return errors.New("multiple targets require pack")
	}
	return Snapshot(o.Out, func(stage string) error {
		var first *compiler.Package
		for _, t := range targets {
			p, env, err := o.Load(ctx, t)
			if err != nil {
				return err
			}
			if first == nil {
				first = p
				if o.Meta.Name == "" {
					o.Meta.Name = strings.ToLower(p.Name)
				}
				if o.Meta.Version == "" {
					o.Meta.Version = "0.0.0"
				}
				if err = o.Meta.Validate(); err != nil {
					return err
				}
			} else if first.DTS() != p.DTS() {
				return fmt.Errorf("target %s has a different API", t.ID)
			}
			files, err := codegen.Generate(p)
			if err != nil {
				return err
			}
			dir := stage
			if split {
				dir = filepath.Join(stage, t.ID)
				if err = pack.Write(dir, map[string][]byte{"package.json": pack.Platform(o.Meta, t).Manifest()}); err != nil {
					return err
				}
			}
			if genOnly || o.Emit {
				if err = pack.Write(filepath.Join(dir, "generated"), files); err != nil {
					return err
				}
			}
			if !genOnly {
				if err = o.native(ctx, env, files, dir); err != nil {
					return fmt.Errorf("%s: %w", t.ID, err)
				}
			}
		}
		root := stage
		if split {
			root = filepath.Join(stage, "main")
		} else {
			targets = nil
		}
		js, err := pack.Files(first, o.Meta, targets)
		if err != nil {
			return err
		}
		return pack.Write(root, js)
	})
}

func (o Options) native(ctx context.Context, env []string, files map[string][]byte, out string) error {
	tmp, err := os.MkdirTemp(o.Source, ".gonapi-build-")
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
		args = append(args, "-ldflags=-s -w")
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
	b, err := os.ReadFile(dest)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "addon.node"), b, 0644)
}
