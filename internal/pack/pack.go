// Package pack builds installable npm packages with explicit file allowlists.
package pack

import (
	"encoding/json"
	"fmt"
	"github.com/mkusaka/gonapi/internal/compiler"
	"github.com/mkusaka/gonapi/internal/toolchain"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var validName = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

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

func (m Meta) Validate() error {
	if len(m.Name) > 214 || !validName.MatchString(m.Name) || !versionPattern.MatchString(m.Version) {
		return fmt.Errorf("invalid npm package name or version")
	}
	return nil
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
	m.Files = []string{m.Main, "index.mjs", m.Types}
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
			if len(name) > 214 {
				return nil, fmt.Errorf("platform package name too long")
			}
			m.Optional[name] = m.Version
			js += fmt.Sprintf("case %q: module.exports = require(%q); break\n", t.ID, name)
		}
		js += "default: throw new Error('Unsupported gonapi target ' + id)\n}\n} catch (error) {\n  if (process.platform === 'linux' && process.report?.getReport && !process.report.getReport().header.glibcVersionRuntime) throw new Error('gonapi requires glibc on Linux', { cause: error })\n  throw error\n}\n"
	}
	esm := "import binding from './index.js'\nexport default binding\n"
	for i, f := range p.Funcs {
		if f.Receiver == "" || f.Constructor {
			esm += fmt.Sprintf("const fn%d = binding.%s\nexport { fn%d as %s }\n", i, f.JSName, i, f.JSName)
		}
	}
	return map[string][]byte{"package.json": m.Manifest(), "index.d.ts": []byte(p.DTS()), "index.js": []byte(js), "index.mjs": []byte(esm)}, nil
}

func Platform(m Meta, t toolchain.Target) Meta {
	r := Meta{Name: m.Name + "-" + t.ID, Version: m.Version, OS: []string{t.Platform}, CPU: []string{t.CPU}, Main: "addon.node", Files: []string{"addon.node"}}
	if t.OS == "linux" {
		r.Libc = []string{"glibc"}
	}
	return r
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
