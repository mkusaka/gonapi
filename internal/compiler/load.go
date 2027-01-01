package compiler

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	// CacheIdentity requests dependency build IDs for opt-in native reuse.
	CacheIdentity bool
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
	fields := "ImportPath,Name,Dir,GoFiles,CgoFiles,Export"
	args := []string{"list", "-export"}
	if opts.CacheIdentity {
		args = append(args, "-deps")
		fields += ",DepOnly,Standard,BuildID,CFiles,CXXFiles,MFiles,HFiles,FFiles,SFiles,SwigFiles,SwigCXXFiles,SysoFiles,Module"
	}
	args = append(args, "-json="+fields)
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
	var root packageListing
	var deps []packageListing
	found := false
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var p packageListing
		err := dec.Decode(&p)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read Go package listing: %w", err)
		}
		if opts.CacheIdentity {
			deps = append(deps, p)
		}
		if p.DepOnly {
			continue
		}
		if found {
			return nil, fmt.Errorf("expected one Go package, found multiple")
		}
		root, found = p, true
	}
	if !found {
		return nil, fmt.Errorf("expected one importable package, found none")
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
	result, err := analyze(fset, src, pkg, opts.Include)
	if err == nil && opts.CacheIdentity {
		result.CacheIdentity = dependencyIdentity(deps)
	}
	return result, err
}

type packageListing struct {
	ImportPath, Name, Dir, Export, BuildID     string
	DepOnly, Standard                          bool
	GoFiles, CgoFiles                          []string
	CFiles, CXXFiles, MFiles, HFiles, FFiles   []string
	SFiles, SwigFiles, SwigCXXFiles, SysoFiles []string
	Module                                     *cacheModule
}

// Go compile action IDs cover selected source and transitive Go package
// inputs, but do not promise to track external native libraries and headers.
// Only standard-library native code from the selected Go installation is
// eligible here. Empty identity deliberately disables output reuse.
func dependencyIdentity(deps []packageListing) string {
	ids := make(map[string]string, len(deps))
	modules := map[string]*cacheModule{}
	inputs := map[string]string{}
	for _, p := range deps {
		if p.ImportPath == "unsafe" && p.Standard && p.BuildID == "" {
			continue
		}
		if p.ImportPath == "" || p.BuildID == "" {
			return ""
		}
		if !p.Standard && len(p.CgoFiles)+len(p.CFiles)+len(p.CXXFiles)+len(p.MFiles)+len(p.HFiles)+len(p.FFiles)+len(p.SFiles)+len(p.SwigFiles)+len(p.SwigCXXFiles)+len(p.SysoFiles) != 0 {
			return ""
		}
		ids[p.ImportPath] = p.BuildID
		if p.Module != nil {
			m := p.Module
			if !hashModuleFiles(m, inputs) {
				return ""
			}
			modules[m.Path] = m
		}
	}
	if len(ids) == 0 {
		return ""
	}
	raw, err := json.Marshal(struct {
		IDs     map[string]string
		Modules map[string]*cacheModule
		Inputs  map[string]string
	}{ids, modules, inputs})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// Module metadata and go.mod bytes may determine linker-only settings
// independently of a package's compile action ID.
type cacheModule struct {
	Path, Version, GoVersion, GoMod, Dir, Sum, GoModSum string
	Main                                                bool
	Replace                                             *cacheModule
}

func hashModuleFiles(m *cacheModule, inputs map[string]string) bool {
	if m == nil {
		return true
	}
	path := m.GoMod
	if path != "" {
		if _, ok := inputs[path]; !ok {
			b, err := os.ReadFile(path)
			if err != nil {
				return false
			}
			inputs[path] = fmt.Sprintf("%x", sha256.Sum256(b))
			if filepath.Base(path) == "go.mod" {
				sum := filepath.Join(filepath.Dir(path), "go.sum")
				b, err := os.ReadFile(sum)
				if err != nil && !os.IsNotExist(err) {
					return false
				}
				if err == nil {
					inputs[sum] = fmt.Sprintf("%x", sha256.Sum256(b))
				}
			}
		}
	}
	return hashModuleFiles(m.Replace, inputs)
}
