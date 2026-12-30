package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Options selects a package, build context and optional allowlist of functions.
// Env overlays the current environment. Include permits unannotated Go functions.
type Options struct {
	ImportPath string
	Include    []string
	Env        []string
	Tags       []string
}

func Load(dir string) (*Package, error) { return LoadWith(dir, Options{}) }

func LoadWith(dir string, opts Options) (*Package, error) {
	return LoadWithContext(context.Background(), dir, opts)
}

// LoadWithContext asks Go to select files and resolve types using the same build tags,
// platform and module graph as the native build. Read the root export data too:
// type checking it a second time would require reimplementing cgo and //go:embed.
func LoadWithContext(ctx context.Context, dir string, opts Options) (*Package, error) {
	path := opts.ImportPath
	if path == "" {
		path = "."
	}
	args := []string{"list", "-export", "-json=ImportPath,Name,Dir,GoFiles,CgoFiles,Export"}
	if len(opts.Tags) > 0 {
		args = append(args, "-tags="+strings.Join(opts.Tags, ","))
	}
	args = append(args, "--", path)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), opts.Env...)
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("load Go package: %s", strings.TrimSpace(string(e.Stderr)))
		}
		return nil, fmt.Errorf("load Go package: %w", err)
	}
	type listing struct {
		ImportPath, Name, Dir, Export string
		GoFiles, CgoFiles             []string
	}
	var root listing
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("expected one importable package: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("expected one Go package, found multiple")
	}
	if root.Name == "" || root.Name == "main" {
		return nil, fmt.Errorf("expected an importable Go package (not package main)")
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(name string) (io.ReadCloser, error) {
		// Unified Go export data includes all types reachable from this
		// package's public API. No transitive source listing is needed.
		if name != root.ImportPath {
			return nil, fmt.Errorf("unexpected import %q", name)
		}
		return os.Open(root.Export)
	})
	pkg, err := imp.Import(root.ImportPath)
	if err != nil {
		return nil, fmt.Errorf("read Go export data (use matching Go toolchains): %w", err)
	}
	names := append(root.GoFiles, root.CgoFiles...)
	slices.Sort(names)
	src := make([]*ast.File, 0, len(names))
	for _, name := range names {
		file, err := parser.ParseFile(fset, filepath.Join(root.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		src = append(src, file)
	}
	return analyze(fset, src, pkg, opts.Include)
}
