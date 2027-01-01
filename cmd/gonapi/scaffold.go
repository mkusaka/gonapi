package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mkusaka/gonapi/internal/pack"
)

const minimumGoVersion = "1.27.5"

func scaffold(ctx context.Context, cmd string, args []string) error {
	if cmd == "init" {
		flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
		flags.Usage = func() {
			fmt.Fprintln(flags.Output(), "gonapi init (write gonapi.toml without changing existing source)")
		}
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("init takes no arguments")
		}
		return writeExclusive("gonapi.toml", []byte(defaultConfig("")))
	}
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	module := flags.String("module", "", "Go module path (default: example.com/<package-name>)")
	name := flags.String("name", "", "npm package name (default: inferred from directory)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "gonapi new DIR [-module GO_MODULE] [-name NPM_NAME]")
		flags.PrintDefaults()
	}
	// Accept a directory first or after all flags.
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		args = append(append([]string{}, args[1:]...), args[0])
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("use new DIR")
	}
	dir := flags.Arg(0)
	if *name == "" {
		*name = scaffoldName(filepath.Base(filepath.Clean(dir)))
	}
	if err := (pack.Meta{Name: *name, Version: "0.1.0"}).Validate(); err != nil {
		return err
	}
	if *module == "" {
		*module = "example.com/" + filepath.Base(*name)
	}
	if strings.HasPrefix(*module, "-") {
		return errors.New("invalid Go module path")
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}

	var created []string
	failed := true
	defer func() {
		if failed {
			for _, path := range created {
				_ = os.Remove(path)
			}
			_ = os.Remove(dir)
		}
	}()
	// Ask Go to validate module paths, including the Go module version suffix.
	// Both commands are local operations and do not resolve dependencies.
	for _, a := range [][]string{{"mod", "init", *module}, {"mod", "edit", "-go=" + minimumGoVersion}} {
		c := exec.CommandContext(ctx, "go", a...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off")
		out, err := c.CombinedOutput()
		if len(created) == 0 {
			if _, e := os.Stat(filepath.Join(dir, "go.mod")); e == nil {
				created = append(created, filepath.Join(dir, "go.mod"))
			}
		}
		if err != nil {
			return fmt.Errorf("initialize Go module: %w\n%s", err, out)
		}
	}
	files, err := scaffoldFiles(*name)
	if err != nil {
		return err
	}
	for path, data := range files {
		path = filepath.Join(dir, path)
		if err := writeExclusive(path, []byte(data)); err != nil {
			return err
		}
		created = append(created, path)
	}
	failed = false
	fmt.Println("Project created. Run gonapi doctor, npm run build and npm test in the new directory.")
	return nil
}

func scaffoldName(base string) string {
	s := strings.Map(func(r rune) rune {
		switch {
		case 'a' <= r && r <= 'z' || '0' <= r && r <= '9' || r == '-' || r == '_' || r == '.':
			return r
		default:
			return '-'
		}
	}, strings.ToLower(base))
	s = strings.Trim(s, "-_.")
	if len(s) > 180 {
		s = strings.TrimRight(s[:180], "-_.")
	}
	if s == "" {
		s = "addon"
	}
	if err := (pack.Meta{Name: s, Version: "0.1.0"}).Validate(); err != nil {
		s = "gonapi-" + s
	}
	return s
}

func defaultConfig(name string) string {
	text := "[package]\nsource = \".\"\nversion = \"0.1.0\"\n"
	if name != "" {
		text += fmt.Sprintf("name = %q\n", name)
	}
	return text + "\n[build]\ncompiler = \"auto\"\n"
}

func writeExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func scaffoldFiles(name string) (map[string]string, error) {
	manifest, err := json.MarshalIndent(map[string]any{
		"name": name, "version": "0.1.0", "private": true,
		"engines": map[string]string{"node": pack.MinimumNodeVersion},
		"scripts": map[string]string{
			"build": "gonapi build", "dev": "gonapi dev", "test": "gonapi test",
			"generate": "gonapi gen", "typecheck": "tsc --noEmit",
			"pack:native": "gonapi pack",
		},
		"devDependencies": map[string]string{
			"typescript": "6.0.3", "@types/node": "24.19.5",
		},
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"addon.go": `package addon

//napi:export
func Add(a, b float64) float64 { return a + b }
`,
		"addon_test.go": `package addon

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(20, 22); got != 42 {
		t.Fatalf("Add = %v, want 42", got)
	}
}
`,
		"addon.test.cjs": `const { test } = require('node:test')
const assert = require('node:assert/strict')
const { add } = require('./dist')

test('calls the generated native addon', () => {
  assert.equal(add(20, 22), 42)
})
`,
		"types.check.ts": `import { add } from './dist/index.js'

const result: number = add(20, 22)
void result
// @ts-expect-error Number arguments are required.
add("20", 22)
`,
		"tsconfig.json": `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "module": "NodeNext",
    "moduleResolution": "NodeNext",
    "target": "ES2022",
    "types": ["node"]
  },
  "include": ["types.check.ts"]
}
`,
		".gitignore":   "/dist/\n/npm/\n/node_modules/\n/.gonapi-build-*/\n/.gonapi-stage-*/\n*.gonapi-lock/\n",
		"package.json": string(manifest) + "\n",
		"gonapi.toml":  defaultConfig(name),
		"README.md": `# Native addon

Write Go functions in addon.go and call them from Node.js.

- Install the gonapi CLI, Go and Node.js.
- Run gonapi doctor to check the development environment.
- Run npm run build to generate the native addon and TypeScript declarations.
  If no system compiler is available, an online build can fetch managed Zig.
  Use gonapi doctor -check to verify linking and loading.
- Run npm test to test Go and JavaScript.
- Use npm install and npm run typecheck to check the TypeScript consumer.
- Run npm run dev to rebuild on source changes. Restart Node to load a new binary.
- Run npm run pack:native to prepare npm package directories for the host target.
  To distribute other targets, select them explicitly and follow the release
  workflow. Managed Zig alone does not include every macOS SDK library.

The root package is private. Inspect the generated packages before distribution.

Read the [developer workflow](https://github.com/mkusaka/gonapi/blob/main/docs/ux.md)
for monorepos and troubleshooting, and the [compiler contract](https://github.com/mkusaka/gonapi/blob/main/docs/compiler.md)
for Go-to-TypeScript type mapping.
`,
	}, nil
}
