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

	"github.com/mkusaka/gonapi/internal/build"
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
	originalCompiler := spec.build.Compiler
	spec.build = spec.build.ForTargets(spec.targets)
	report := inspectEnvironment(ctx, spec)
	if originalCompiler != spec.build.Compiler {
		message := "Multi-target auto mode selects managed Zig for every target."
		if len(spec.targets) == 1 {
			message = "Incremental cache auto mode selects managed Zig for the target."
		}
		report.add("compiler-policy", "info", "", message, "")
	}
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
	requested := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		switch arg {
		case "-json", "--json", "-json=true", "--json=true":
			requested = true
		case "-json=false", "--json=false":
			requested = false
		}
		if optionTakesValue(arg) {
			i++
		}
	}
	return requested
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
	sourceExists := false
	queryDir := spec.build.Source
	if st, err := os.Stat(queryDir); err != nil || !st.IsDir() {
		report.add("source", "error", "", "The selected source is not an existing directory.", "Set package.source or pass -source.")
		queryDir = spec.root
	} else {
		sourceExists = true
	}
	if _, err := exec.LookPath("go"); err != nil {
		report.add("go", "error", "", "The Go executable was not found.", "Install Go "+minimumGoVersion+" or newer and ensure go is on PATH.")
	} else if out, err := probeCommand(ctx, queryDir, goEnv, "go", "env", "-json", "GOVERSION", "GOMOD", "GOWORK"); err != nil ||
		json.Unmarshal(out, &goInfo) != nil || !version.IsValid(goInfo.GOVERSION) {
		report.add("go", "error", "", "Go could not evaluate the selected directory with the local toolchain.", "Check the go.mod and go.work files and install a compatible Go version; run go env GOVERSION in the source for details.")
	} else {
		goAvailable = true
		status, message := checkGoVersion(goInfo.GOVERSION, runtime.Version())
		hint := ""
		if status != "ok" {
			hint = "Matching Go releases are recommended; update the CLI if the source selects a newer Go toolchain."
		}
		report.add("go", status, "", message, hint)
	}
	if goAvailable && sourceExists {
		module, err := os.Stat(goInfo.GOMOD)
		if err != nil || !module.Mode().IsRegular() {
			status := "warning"
			if spec.check {
				status = "error"
			}
			report.add("module", status, "", "No Go module could be found for the source.", "Run gonapi new to create a project, or set -source to an importable Go module.")
		} else {
			report.add("module", "ok", "", "Go module found.", "")
		}
		if goInfo.GOWORK != "" && goInfo.GOWORK != "off" {
			report.add("workspace", "info", "", "A Go workspace is active.", "")
		}
	}
	checkBuildPaths(spec, &report)

	var node struct{ Node, NAPI string }
	raw, err := probeCommand(ctx, spec.root, nil, "node", "-p", "JSON.stringify({node:process.versions.node,napi:process.versions.napi})")
	var major, napi int
	var parseErr, napiErr error
	if err == nil && json.Unmarshal(raw, &node) == nil {
		major, parseErr = strconv.Atoi(strings.SplitN(node.Node, ".", 2)[0])
		napi, napiErr = strconv.Atoi(node.NAPI)
	}
	if err != nil || parseErr != nil || napiErr != nil || !safeVersionText(node.Node) || major < 22 || napi < 8 {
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
	} else {
		report.add("npm", "ok", "", "npm located.", "")
	}

	if goAvailable && sourceExists {
		for _, target := range spec.targets {
			switch target.ID {
			case "linux-x64-gnu", "linux-arm64-gnu", "darwin-arm64", "win32-x64":
			default:
				report.add("target", "warning", target.ID, "This target is accepted but is outside the verified native host matrix.", "Qualify the addon on a matching Node host before distribution.")
			}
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
	if version.Compare(version.Lang(actual), version.Lang(cli)) > 0 {
		return "error", "Go " + actual + " is newer than the CLI toolchain " + cli + "."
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

const darwinSDKHint = "Build on macOS with -compiler system and a supported Apple SDK, or provide a compatible custom cross-compiler and properly licensed SDK."

// The toolchain executable and version probe cannot establish SDK/linker
// availability. In particular, the pinned managed Zig distribution omits
// some Darwin system libraries required by ordinary Go packages.
func checkDarwinSDK(target toolchain.Target, zig bool, report *doctorReport) {
	if target.OS == "darwin" && (zig || runtime.GOOS != "darwin") {
		report.add("darwin-sdk", "warning", target.ID, "A compatible macOS SDK and linker are required. Managed Zig alone may not supply system libraries such as libresolv.", "Use doctor -check to validate linking. "+darwinSDKHint)
	}
}

func checkCompiler(ctx context.Context, spec commandOptions, target toolchain.Target, report *doctorReport) {
	o := spec.build
	// Inspect the cache without downloading anything, even for online builds.
	o.Offline = true
	env, err := o.Env(ctx, target)
	if err != nil {
		if errors.Is(err, toolchain.ErrZigNotInstalled) {
			status := "warning"
			if spec.build.Offline {
				status = "error"
			}
			report.add("compiler", status, target.ID, "The managed Zig distribution is not cached.", "An online build can fetch it automatically. Run gonapi toolchain install before going offline.")
			checkDarwinSDK(target, true, report)
			if _, err := exec.LookPath("tar"); err != nil {
				report.add("tar", "error", target.ID, "tar is unavailable for extracting the managed Zig distribution.", "Install tar or point GONAPI_ZIG at an independently trusted Zig distribution.")
			}
			return
		}
		report.add("compiler", "error", target.ID, "The configured compiler could not be resolved from installed tools or the managed cache.", "Run gonapi toolchain install, select -compiler zig, or correct the configured compiler and CC.")
		if _, err := exec.LookPath("tar"); err != nil {
			report.add("tar", "warning", target.ID, "tar is unavailable for extracting a managed Zig download.", "Install an archive extractor named tar before prefetching Zig.")
		}
		return
	}
	raw, err := probeCommand(ctx, spec.build.Source, env, "go", "env", "CC")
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
		checkDarwinSDK(target, true, report)
		raw, err := probeCommand(ctx, spec.root, nil, path, "version")
		v := strings.TrimSpace(string(raw))
		if err != nil || v == "" {
			report.add("compiler", "error", target.ID, "The selected Zig executable failed its version probe.", "Reinstall the managed toolchain or check GONAPI_ZIG.")
			return
		}
		status := "ok"
		hint := ""
		if os.Getenv("GONAPI_ZIG") != "" {
			status = "warning"
			hint = "An external Zig override bypasses the managed archive checksum. Verify its origin and compatibility."
		} else if v != toolchain.ZigVersion {
			status = "error"
			hint = "Inspect the existing managed Zig cache and reinstall the expected distribution."
		}
		message := "Zig answered its version probe (expected managed version " + toolchain.ZigVersion + ")."
		if safeVersionText(v) {
			message = "Using Zig " + v + " (expected managed version " + toolchain.ZigVersion + ")."
		}
		report.add("compiler", status, target.ID, message, hint)
	} else {
		checkDarwinSDK(target, false, report)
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
		o.Cache = false
		if !spec.quiet && !spec.json {
			o.Progress = printProgress
		}
		if err := o.Run(ctx, []toolchain.Target{t}, false, false); err != nil {
			if !spec.json && !spec.quiet {
				fmt.Fprintln(os.Stderr, err)
			}
			hint := "Run gonapi build for the compiler diagnostic and check dependencies, source signatures and toolchain support."
			if t.OS == "darwin" {
				hint += " " + darwinSDKHint
			}
			report.add("link", "error", t.ID, "The configured project failed to build and link.", hint)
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

func checkBuildPaths(spec commandOptions, report *doctorReport) {
	if err := build.CheckOutput(spec.build.Out); err != nil {
		report.add("output", "error", "", "The configured output is reserved, edited, or cannot be accessed.", "Wait for active commands. Inspect interrupted reservations before recovery, or choose a fresh -out directory.")
	} else {
		report.add("output", "ok", "", "No conflicting output was detected.", "")
	}
	for _, t := range spec.targets {
		if _, err := os.Lstat(sourceReservation(spec, t)); !os.IsNotExist(err) {
			report.add("reservation", "error", t.ID, "The source build reservation exists or cannot be accessed.", "Wait for the active build or inspect the .gonapi-build directory. See the release recovery guidance before removing any files.")
		}
	}
	if spec.build.LicenseFile != "" {
		if st, err := os.Stat(spec.build.LicenseFile); err != nil || !st.Mode().IsRegular() {
			report.add("license", "error", "", "The selected application license is not an accessible regular file.", "Correct package.license_file or -license-file.")
		} else {
			report.add("license", "ok", "", "Application license file found.", "")
		}
	}
}

func safeVersionText(v string) bool {
	if len(v) == 0 || len(v) > 80 || v[0] < '0' || v[0] > '9' {
		return false
	}
	for _, r := range v {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '+' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
