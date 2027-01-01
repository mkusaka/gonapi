// Package pack builds installable npm packages with explicit file allowlists.
package pack

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkusaka/gonapi/internal/compiler"
	"github.com/mkusaka/gonapi/internal/toolchain"
)

const noticeName = "THIRD-PARTY-NOTICES.txt"

// MinimumNodeVersion is the earliest Node release line tested on the native matrix.
const MinimumNodeVersion = ">=22"

//go:embed THIRD-PARTY-NOTICES.txt
var notices string

// Conditional exports are evaluated in insertion order by Node and TypeScript.
type Conditions struct {
	Types   string `json:"types"`
	Import  string `json:"import"`
	Require string `json:"require"`
}

// Streams have a separate declaration per module format to satisfy
// TypeScript's NodeNext resolution for dual-mode packages.
type StreamEntry struct {
	Types   string `json:"types"`
	Default string `json:"default"`
}
type StreamConditions struct {
	Import  StreamEntry `json:"import"`
	Require StreamEntry `json:"require"`
}
type PackageExports struct {
	Main   Conditions       `json:"."`
	Stream StreamConditions `json:"./stream"`
}

//go:embed assets/stream.cjs
var streamCJS []byte

//go:embed assets/stream.mjs
var streamESM []byte

//go:embed assets/stream.d.ts
var streamTypes []byte

type Meta struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Description string            `json:"description,omitempty"`
	License     string            `json:"license,omitempty"`
	Repository  string            `json:"repository,omitempty"`
	Homepage    string            `json:"homepage,omitempty"`
	Author      string            `json:"author,omitempty"`
	Engines     map[string]string `json:"engines,omitempty"`
	Main        string            `json:"main"`
	Types       string            `json:"types,omitempty"`
	Files       []string          `json:"files"`
	Exports     *PackageExports   `json:"exports,omitempty"`
	Optional    map[string]string `json:"optionalDependencies,omitempty"`
	OS          []string          `json:"os,omitempty"`
	CPU         []string          `json:"cpu,omitempty"`
	Libc        []string          `json:"libc,omitempty"`
	// ApplicationLicense is explicitly selected. Its source path is never
	// serialized into package metadata.
	ApplicationLicense []byte `json:"-"`
}

func (m Meta) Manifest() []byte { b, _ := json.MarshalIndent(m, "", "  "); return append(b, '\n') }

// Files generates the root package (split if platform packages are specified).
// A direct native package passes its platform constraints in m.
func Files(p *compiler.Package, m Meta, targets []toolchain.Target) (map[string][]byte, error) {
	if m.Name == "" {
		m.Name = strings.ToLower(p.Name)
	}
	if m.Version == "" {
		m.Version = "0.0.0"
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	m.Engines = map[string]string{"node": MinimumNodeVersion}
	m.Main = "index.js"
	m.Types = "index.d.ts"
	m.Exports = &PackageExports{
		Main: Conditions{Types: "./index.d.ts", Import: "./index.mjs", Require: "./index.js"},
		Stream: StreamConditions{
			Import:  StreamEntry{Types: "./stream.d.mts", Default: "./stream.mjs"},
			Require: StreamEntry{Types: "./stream.d.cts", Default: "./stream.cjs"},
		},
	}
	m.Files = []string{m.Main, "index.mjs", m.Types, noticeName, "stream.cjs", "stream.mjs", "stream.d.cts", "stream.d.mts"}
	if len(m.ApplicationLicense) != 0 {
		m.Files = append(m.Files, "LICENSE")
	}
	js := "'use strict'\n"
	if len(targets) == 0 {
		js += "module.exports = require('./addon.node')\n"
		m.Files = append(m.Files, "addon.node")
	} else {
		m.Optional = map[string]string{}
		js += "const id = process.platform + '-' + process.arch + (process.platform === 'linux' ? '-gnu' : '')\n"
		js += "try {\n"
		js += "switch (id) {\n"
		for _, t := range targets {
			name := m.Name + "-" + t.ID
			if !validPackageName(name) {
				return nil, fmt.Errorf("invalid platform package name after appending target suffix")
			}
			m.Optional[name] = m.Version
			js += fmt.Sprintf("case %q: module.exports = require(%q); break\n", t.ID, name)
		}
		js += fmt.Sprintf(platformFallback, m.Name+"-")
	}
	esm := "import binding from './index.js'\nexport default binding\n"
	async := false
	for i, f := range p.Funcs {
		async = async || f.Async
		if f.Receiver == "" || f.Constructor {
			esm += fmt.Sprintf("const fn%d = binding.%s\nexport { fn%d as %s }\n", i, f.JSName, i, f.JSName)
		}
	}
	if async {
		esm += "export const $gonapi = binding.$gonapi\n"
	}
	files := map[string][]byte{noticeName: []byte(notices), "package.json": m.Manifest(), "index.d.ts": []byte(p.DTS()), "index.js": []byte(js), "index.mjs": []byte(esm)}
	files["stream.cjs"] = streamCJS
	files["stream.mjs"] = streamESM
	files["stream.d.cts"] = streamTypes
	files["stream.d.mts"] = streamTypes
	if len(m.ApplicationLicense) != 0 {
		files["LICENSE"] = m.ApplicationLicense
	}
	return files, nil
}

// Keep the success path to a single literal require. Only diagnose a missing
// platform dependency when resolution itself fails. A successfully resolved
// module may raise MODULE_NOT_FOUND during its own initialization.
const platformFallback = `default: throw Object.assign(new Error('Unsupported gonapi target ' + id + '. This package does not contain a native binary for the current platform.'), { code: 'ERR_GONAPI_UNSUPPORTED_TARGET' })
}
} catch (error) {
  if (error?.code === 'MODULE_NOT_FOUND') {
    const name = %q + id
    try {
      require.resolve(name)
    } catch (resolution) {
      if (resolution?.code === 'MODULE_NOT_FOUND') {
        if (process.platform === 'linux' && process.report?.getReport && !process.report.getReport().header.glibcVersionRuntime) {
          throw Object.assign(new Error('gonapi requires glibc on Linux', { cause: error }), { code: 'ERR_GONAPI_LIBC' })
        }
        const missing = new Error('Missing native package or binary for ' + name + '. Reinstall with optional dependencies enabled.')
        missing.code = 'MODULE_NOT_FOUND'
        throw missing
      }
    }
  }
  if (error?.code === 'ERR_DLOPEN_FAILED' && process.platform === 'linux' && process.report?.getReport && !process.report.getReport().header.glibcVersionRuntime) {
    throw Object.assign(new Error('gonapi requires glibc on Linux', { cause: error }), { code: 'ERR_GONAPI_LIBC' })
  }
  throw error
}
`

// ForTarget guards a native archive against installation on the wrong platform.
func (m Meta) ForTarget(t toolchain.Target) Meta {
	m.OS = []string{t.Platform}
	m.CPU = []string{t.CPU}
	m.Libc = nil
	if t.OS == "linux" {
		m.Libc = []string{"glibc"}
	}
	m.Engines = map[string]string{"node": MinimumNodeVersion}
	return m
}

func Platform(m Meta, t toolchain.Target) Meta {
	m = m.ForTarget(t)
	m.Name += "-" + t.ID
	m.Main = "addon.node"
	m.Files = []string{"addon.node", noticeName}
	if len(m.ApplicationLicense) != 0 {
		m.Files = append(m.Files, "LICENSE")
	}
	m.Types = ""
	m.Exports = nil
	m.Optional = nil
	return m
}

func PlatformFiles(m Meta, t toolchain.Target) map[string][]byte {
	files := map[string][]byte{"package.json": Platform(m, t).Manifest(), noticeName: []byte(notices)}
	if len(m.ApplicationLicense) != 0 {
		files["LICENSE"] = m.ApplicationLicense
	}
	return files
}

func Write(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for name, data := range files {
		if !filepath.IsLocal(name) {
			return fmt.Errorf("invalid generated file name")
		}
		dst := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0644); err != nil {
			return err
		}
	}
	return nil
}
