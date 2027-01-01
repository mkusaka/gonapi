package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mkusaka/gonapi/internal/toolchain"
)

var errDoctorFailed = errors.New("development environment is not ready")

type diagnostic struct {
	Code    string `json:"code"`
	Status  string `json:"status"`
	Target  string `json:"target,omitempty"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

type doctorReport struct {
	SchemaVersion int          `json:"schemaVersion"`
	Mode          string       `json:"mode"`
	Host          string       `json:"host"`
	CLIGoVersion  string       `json:"cliGoVersion"`
	Ready         bool         `json:"ready"`
	Checks        []diagnostic `json:"checks"`
}

func (r *doctorReport) add(code, status, target, message, hint string) {
	r.Checks = append(r.Checks, diagnostic{code, status, target, message, hint})
	if status == "error" {
		r.Ready = false
	}
}

func doctor(ctx context.Context, spec commandOptions) error {
	report := inspectEnvironment(ctx, spec)
	if spec.check {
		report.Mode = "link"
	}
	if spec.check && report.Ready {
		probeBuild(ctx, spec, &report)
	} else if spec.check {
		report.add("link", "skipped", "", "Link probe skipped until required tools are available.", "")
	}
	return renderDoctor(report, spec.json)
}

func renderDoctor(report doctorReport, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		fmt.Printf("gonapi doctor (%s; CLI %s)\n", report.Host, report.CLIGoVersion)
		for _, check := range report.Checks {
			target := ""
			if check.Target != "" {
				target = " [" + check.Target + "]"
			}
			fmt.Printf("%-8s %s%s: %s\n", check.Status, check.Code, target, check.Message)
			if check.Hint != "" {
				fmt.Println("         " + check.Hint)
			}
		}
		if report.Ready && report.Mode == "link" {
			fmt.Println("Build and available host load probes passed.")
		} else if report.Ready {
			fmt.Println("Prerequisite probes passed. Use -check to validate linking and available host loading.")
		} else {
			fmt.Println("Resolve the required checks and run gonapi doctor again.")
		}
	}
	if !report.Ready {
		return errDoctorFailed
	}
	return nil
}

func newDoctorReport() doctorReport {
	return doctorReport{SchemaVersion: 1, Mode: "prerequisites", Host: toolchain.Host(), CLIGoVersion: runtime.Version(), Ready: true}
}

func doctorJSONRequested(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "-json", "--json", "-json=true", "--json=true":
			return true
		}
	}
	return false
}

func inspectEnvironment(ctx context.Context, spec commandOptions) doctorReport {
	report := newDoctorReport()
	if spec.config == "" {
		report.add("config", "info", "", "Using command defaults; no configuration was found.", "Use gonapi init to configure an existing module.")
	} else {
		report.add("config", "ok", "", "Configuration loaded.", "")
	}

	goEnv := []string{"GOTOOLCHAIN=local", "GOPROXY=off", "GONOPROXY=none"}
	var goInfo struct{ GOVERSION, GOMOD, GOWORK string }
	goAvailable := false
	if out, err := probeCommand(ctx, spec.root, goEnv, "go", "env", "-json", "GOVERSION", "GOMOD", "GOWORK"); err != nil ||
		json.Unmarshal(out, &goInfo) != nil || !version.IsValid(goInfo.GOVERSION) {
		report.add("go", "error", "", "A compatible Go executable could not be queried.", "Install Go "+minimumGoVersion+" and ensure go is on PATH. Check whether the project requests a different toolchain.")
	} else {
		goAvailable = true
		status, message := checkGoVersion(goInfo.GOVERSION, runtime.Version())
		report.add("go", status, "", message, "Use the same Go release series as the CLI; matching patch versions are recommended.")
	}
	if st, err := os.Stat(spec.build.Source); err != nil || !st.IsDir() {
		report.add("source", "error", "", "The selected source is not an existing directory.", "Set package.source or pass -source.")
	} else if goAvailable {
		gomod, err := probeCommand(ctx, spec.build.Source, goEnv, "go", "env", "GOMOD")
		module, statErr := os.Stat(strings.TrimSpace(string(gomod)))
		if err != nil || statErr != nil || !module.Mode().IsRegular() {
			status := "warning"
			if spec.check {
				status = "error"
			}
			report.add("module", status, "", "No Go module could be found for the source.", "Run gonapi new to create a project, or set -source to an importable Go module.")
		} else {
			report.add("module", "ok", "", "Go module found.", "")
		}
	}

	var node struct{ Node, NAPI string }
	raw, err := probeCommand(ctx, spec.root, nil, "node", "-p", "JSON.stringify({node:process.versions.node,napi:process.versions.napi})")
	var major, napi int
	var parseErr, napiErr error
	if err == nil && json.Unmarshal(raw, &node) == nil {
		major, parseErr = strconv.Atoi(strings.SplitN(node.Node, ".", 2)[0])
		napi, napiErr = strconv.Atoi(node.NAPI)
	}
	if err != nil || parseErr != nil || napiErr != nil || major < 22 || napi < 8 {
		report.add("node", "error", "", "Node.js 22 or later with Node-API 8 is required for the verified development flow.", "Install a tested Node.js release (22, 24 or 26).")
	} else {
		status := "ok"
		if major != 22 && major != 24 && major != 26 {
			status = "warning"
		}
		report.add("node", status, "", fmt.Sprintf("Node.js %s, Node-API %d.", node.Node, napi), "")
	}
	if _, err := exec.LookPath("npm"); err != nil {
		report.add("npm", "warning", "", "npm could not be located for package installation and scripts.", "Install npm alongside Node.js if you use npm packages.")
	}

	if goAvailable {
		for _, target := range spec.targets {
			checkCompiler(ctx, spec, target, &report)
		}
	}
	return report
}

func checkGoVersion(actual, cli string) (status, message string) {
	if !version.IsValid(actual) || version.Compare(actual, "go"+minimumGoVersion) < 0 {
		return "error", "Go " + minimumGoVersion + " or later is required."
	}
	if !version.IsValid(cli) {
		return "warning", "Go " + actual + " is installed; cannot compare a development CLI toolchain."
	}
	if version.Lang(actual) != version.Lang(cli) {
		return "error", "Go " + actual + " and the CLI toolchain " + cli + " use different release series."
	}
	if actual != cli {
		return "warning", "Go " + actual + " differs from the CLI toolchain " + cli + "."
	}
	return "ok", "Using " + actual + "."
}

func probeCommand(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), env...)
	return c.Output()
}

// First word of Go's CC command line, which may quote a compiler path with
// spaces. The Go tool itself interprets subsequent compiler arguments.
func compilerExecutable(cc string) string {
	cc = strings.TrimSpace(cc)
	if cc == "" {
		return ""
	}
	if cc[0] == '"' || cc[0] == '\'' {
		i := strings.IndexByte(cc[1:], cc[0])
		if i < 0 {
			return ""
		}
		return cc[1 : i+1]
	}
	return strings.Fields(cc)[0]
}

func checkCompiler(ctx context.Context, spec commandOptions, target toolchain.Target, report *doctorReport) {
	o := spec.build
	// Inspect the cache without downloading anything, even for online builds.
	o.Offline = true
	env, err := o.Env(ctx, target)
	if err != nil {
		report.add("compiler", "error", target.ID, "The configured compiler could not be resolved from installed tools or the managed cache.", "Run gonapi toolchain install, select -compiler zig, or correct the configured compiler and CC.")
		if _, err := exec.LookPath("tar"); err != nil {
			report.add("tar", "warning", target.ID, "tar is unavailable for extracting a managed Zig download.", "Install an archive extractor named tar before prefetching Zig.")
		}
		return
	}
	raw, err := probeCommand(ctx, spec.root, env, "go", "env", "CC")
	cc := strings.TrimSpace(string(raw))
	executable := compilerExecutable(cc)
	if err != nil || executable == "" {
		report.add("compiler", "error", target.ID, "Go could not resolve the C compiler command.", "Check CC or use the managed Zig compiler.")
		return
	}
	path, err := exec.LookPath(executable)
	if err != nil {
		report.add("compiler", "error", target.ID, "The selected C compiler executable was not found.", "Set CC to an installed compatible compiler or use gonapi toolchain install and -compiler zig.")
		return
	}
	if strings.Contains(cc, " cc -target ") {
		raw, err := probeCommand(ctx, spec.root, nil, path, "version")
		v := strings.TrimSpace(string(raw))
		if err != nil || v == "" {
			report.add("compiler", "error", target.ID, "The selected Zig executable failed its version probe.", "Reinstall the managed toolchain or check GONAPI_ZIG.")
			return
		}
		status := "ok"
		if v != toolchain.ZigVersion {
			status = "warning"
		}
		report.add("compiler", status, target.ID, "Using Zig "+v+" (expected managed version "+toolchain.ZigVersion+").", "")
	} else {
		if _, err := probeCommand(ctx, spec.root, nil, path, "--version"); err != nil {
			report.add("compiler", "warning", target.ID, "The selected system compiler exists but its version probe was unsuccessful.", "Use doctor -check to confirm that it can link the target.")
		} else {
			report.add("compiler", "ok", target.ID, "The selected system compiler answered its version probe.", "Use doctor -check to confirm that it can link the target.")
		}
	}
}

func probeBuild(ctx context.Context, spec commandOptions, report *doctorReport) {
	tmp, err := os.MkdirTemp("", "gonapi-doctor-")
	if err != nil {
		report.add("link", "error", "", "Could not create a temporary build directory.", "Check free disk space and temporary directory permissions.")
		return
	}
	defer os.RemoveAll(tmp)
	for _, t := range spec.targets {
		o := spec.build
		o.Out = filepath.Join(tmp, t.ID)
		if err := o.Run(ctx, []toolchain.Target{t}, false, false); err != nil {
			if !spec.json && !spec.quiet {
				fmt.Fprintln(os.Stderr, err)
			}
			report.add("link", "error", t.ID, "The configured project failed to build and link.", "Run gonapi build for the compiler diagnostic and check dependencies, source signatures and toolchain support.")
			continue
		}
		report.add("link", "ok", t.ID, "The configured project linked successfully.", "")
		if t.OS != runtime.GOOS || t.Arch != runtime.GOARCH {
			report.add("load", "skipped", t.ID, "Runtime validation requires the target host.", "")
			continue
		}
		if _, err := probeCommand(ctx, spec.root, nil, "node", "-e", "require(process.argv[1])", o.Out); err != nil {
			report.add("load", "error", t.ID, "Node.js could not load the linked addon.", "Build and load the addon directly to inspect the native loading diagnostic.")
		} else {
			report.add("load", "ok", t.ID, "Node.js loaded the addon on the current host.", "")
		}
	}
}
