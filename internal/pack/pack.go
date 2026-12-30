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

//go:embed THIRD-PARTY-NOTICES.txt
var notices string

// Conditional exports are evaluated in insertion order by Node and TypeScript.
type Conditions struct {
	Types   string `json:"types"`
	Import  string `json:"import"`
	Require string `json:"require"`
}

type Meta struct {
	Name     string            `json:"name"`
	Version  string            `json:"version"`
	Main     string            `json:"main"`
	Types    string            `json:"types,omitempty"`
	Files    []string          `json:"files"`
	Exports  *Conditions       `json:"exports,omitempty"`
	Optional map[string]string `json:"optionalDependencies,omitempty"`
	OS       []string          `json:"os,omitempty"`
	CPU      []string          `json:"cpu,omitempty"`
	Libc     []string          `json:"libc,omitempty"`
}

func (m Meta) Manifest() []byte { b, _ := json.MarshalIndent(m, "", "  "); return append(b, '\n') }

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
	m.Main = "index.js"
	m.Types = "index.d.ts"
	m.Exports = &Conditions{Types: "./index.d.ts", Import: "./index.mjs", Require: "./index.js"}
	m.Files = []string{m.Main, "index.mjs", m.Types, noticeName}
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
	for i, f := range p.Funcs {
		if f.Receiver == "" || f.Constructor {
			esm += fmt.Sprintf("const fn%d = binding.%s\nexport { fn%d as %s }\n", i, f.JSName, i, f.JSName)
		}
	}
	return map[string][]byte{noticeName: []byte(notices), "package.json": m.Manifest(), "index.d.ts": []byte(p.DTS()), "index.js": []byte(js), "index.mjs": []byte(esm)}, nil
}

// Keep the success path to a single literal require. Only diagnose a missing
// platform dependency when resolution itself fails. A successfully resolved
// module may raise MODULE_NOT_FOUND during its own initialization.
const platformFallback = `default: throw new Error('Unsupported gonapi target ' + id)
}
} catch (error) {
  if (error?.code === 'MODULE_NOT_FOUND') {
    const name = %q + id
    try {
      require.resolve(name)
    } catch (resolution) {
      if (resolution?.code === 'MODULE_NOT_FOUND') {
        const missing = new Error('Missing native package or binary for ' + name + '. Reinstall with optional dependencies enabled.')
        missing.code = 'MODULE_NOT_FOUND'
        throw missing
      }
    }
  }
  if (error?.code === 'ERR_DLOPEN_FAILED' && process.platform === 'linux' && process.report?.getReport && !process.report.getReport().header.glibcVersionRuntime) {
    throw new Error('gonapi requires glibc on Linux', { cause: error })
  }
  throw error
}
`

func Platform(m Meta, t toolchain.Target) Meta {
	r := Meta{Name: m.Name + "-" + t.ID, Version: m.Version, OS: []string{t.Platform}, CPU: []string{t.CPU}, Main: "addon.node", Files: []string{"addon.node", noticeName}}
	if t.OS == "linux" {
		r.Libc = []string{"glibc"}
	}
	return r
}

func PlatformFiles(m Meta, t toolchain.Target) map[string][]byte {
	return map[string][]byte{"package.json": Platform(m, t).Manifest(), noticeName: []byte(notices)}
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
