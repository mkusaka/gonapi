package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type watchPaths struct{ dirs, files []string }

// Re-read configuration at every poll so a failed edit can be corrected
// without restarting dev. Keep previous dependency roots on a failed build.
func watch(ctx context.Context, cwd string, args []string, initial commandOptions) error {
	return watchLoop(ctx, cwd, args, initial, buildNow, dependencyPaths)
}

func watchLoop(ctx context.Context, cwd string, args []string, spec commandOptions,
	rebuild func(context.Context, string, commandOptions) error,
	discover func(context.Context, commandOptions) watchPaths) error {
	var deps watchPaths
	var last, lastError string
	for ctx.Err() == nil {
		next, e := parseOptions("dev", args, cwd)
		if e != nil {
			if lastError != e.Error() {
				fmt.Fprintln(os.Stderr, "gonapi dev:", e)
			}
			lastError = e.Error()
			// The first valid configuration must rebuild even if its contents
			// return to the last successful state.
			last = ""
		} else {
			spec = next
			current, err := watchFingerprint(spec, deps)
			if err != nil {
				if lastError != err.Error() {
					fmt.Fprintln(os.Stderr, "gonapi dev:", err)
				}
				lastError = err.Error()
				last = ""
			} else if current != last {
				last, lastError = current, ""
				if err := rebuild(ctx, "dev", spec); err != nil {
					fmt.Fprintln(os.Stderr, "gonapi dev:", err)
				} else {
					updated := discover(ctx, spec)
					// Do not swallow a source or configuration edit that took
					// place during a long build or dependency discovery.
					after, err := watchFingerprint(spec, deps)
					if err == nil && current == after {
						if expanded, err := watchFingerprint(spec, updated); err == nil {
							last = expanded
						}
					}
					deps = updated
					if !spec.quiet {
						fmt.Fprintln(os.Stderr, "gonapi: rebuilt; restart the Node process to load the new binary")
					}
				}
			}
		}
		timer := time.NewTimer(spec.interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func watchFingerprint(spec commandOptions, deps watchPaths) (string, error) {
	h := sha256.New()
	fmt.Fprintln(h, spec.config, spec.build.Source, spec.build.Out)
	h.Write(spec.configHash[:])
	if spec.config != "" {
		// Also capture the current file, including a symlinked configuration.
		// This detects edits between parseOptions and the build's completion.
		content, err := os.ReadFile(spec.config)
		if err != nil {
			return "", err
		}
		h.Write(content)
	}
	paths := append([]string{spec.build.Source}, spec.watch...)
	paths = append(paths, deps.dirs...)
	paths = append(paths, deps.files...)
	if spec.config != "" {
		paths = append(paths, spec.config)
	}
	slices.Sort(paths)
	visited := make(map[string]bool)
	for _, root := range paths {
		root = filepath.Clean(root)
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintln(h, path, "missing")
				return nil
			}
			if err != nil {
				return err
			}
			if entry.IsDir() {
				name := entry.Name()
				if path == spec.build.Out || name == ".git" || name == "node_modules" ||
					(strings.HasPrefix(name, ".gonapi-") || strings.HasSuffix(name, ".gonapi-lock")) {
					return fs.SkipDir
				}
				return nil
			}
			if visited[path] {
				return nil
			}
			visited[path] = true
			info, err := entry.Info()
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintln(h, path, "missing")
				return nil
			}
			if err != nil {
				return err
			}
			fmt.Fprintln(h, path, info.Mode(), info.Size(), info.ModTime().UnixNano())
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("scan watched files: %w", err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type listedModule struct {
	Dir, GoMod, Version string
	Main                bool
	Replace             *listedModule
}

type listedPackage struct {
	Dir      string
	Standard bool
	Module   *listedModule
}

// Watch effective workspace modules and local replacements discovered from
// the same target and tags as the native build. The standard library and
// downloaded module cache are intentionally not scanned.
func dependencyPaths(ctx context.Context, spec commandOptions) watchPaths {
	paths := watchPaths{}
	o := spec.build
	env, err := o.Env(ctx, spec.targets[0])
	if err != nil {
		return paths
	}
	run := func(args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, "go", args...)
		c.Dir = o.Source
		c.Env = append(os.Environ(), env...)
		return c.Output()
	}
	if b, err := run("env", "GOWORK"); err == nil {
		if work := strings.TrimSpace(string(b)); work != "" && work != "off" {
			paths.files = append(paths.files, work, work+".sum")
		}
	}
	args := []string{"list", "-deps", "-json=Dir,Standard,Module"}
	if len(o.Tags) != 0 {
		args = append(args, "-tags="+strings.Join(o.Tags, ","))
	}
	args = append(args, "--", or(o.Import, "."))
	raw, err := run(args...)
	if err != nil {
		if !spec.quiet {
			fmt.Fprintln(os.Stderr, "gonapi: local dependency discovery failed; dev.watch can list additional paths")
		}
		return paths
	}
	paths = appendLocalDependencies(paths, raw)
	return paths
}

func appendLocalDependencies(paths watchPaths, raw []byte) watchPaths {
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var p listedPackage
		if err := dec.Decode(&p); err != nil {
			break
		}
		if p.Standard || p.Module == nil || p.Dir == "" {
			continue
		}
		m := p.Module
		if m.Replace != nil && m.Replace.Version == "" {
			m = m.Replace
		} else if !m.Main {
			continue
		}
		paths.dirs = append(paths.dirs, p.Dir)
		if m.GoMod != "" {
			paths.files = append(paths.files, m.GoMod, filepath.Join(filepath.Dir(m.GoMod), "go.sum"))
		}
	}
	slices.Sort(paths.dirs)
	paths.dirs = slices.Compact(paths.dirs)
	slices.Sort(paths.files)
	paths.files = slices.Compact(paths.files)
	return paths
}
