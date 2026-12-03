// Command logreview is the offline Windows configuration reviewer for the
// finite versioned log-egress contract syntax. It has no network or external
// module dependencies and produces deterministic JSON reports.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"example.com/feedback/task-45152/internal/model"
	"example.com/feedback/task-45152/internal/review"
	"example.com/feedback/task-45152/schema"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is split out for end-to-end tests with captured streams.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "check":
		return cmdCheck(args[1:], stdout, stderr)
	case "equiv":
		return cmdEquiv(args[1:], stdout, stderr)
	case "delta":
		return cmdDelta(args[1:], stdout, stderr)
	case "schema":
		return cmdSchema(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "logreview: unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

type commonFlags struct {
	mode   string
	out    string
	target string
}

func parseFlags(args []string) (positional []string, f commonFlags, err error) {
	f.mode = "auto"
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--mode":
			if i+1 >= len(args) {
				return nil, f, fmt.Errorf("--mode requires a value")
			}
			i++
			f.mode = args[i]
			if f.mode != "auto" && f.mode != "brute" && f.mode != "shared" {
				return nil, f, fmt.Errorf("--mode must be auto|brute|shared, got %q", f.mode)
			}
		case strings.HasPrefix(a, "--mode="):
			f.mode = strings.TrimPrefix(a, "--mode=")
		case a == "--out":
			if i+1 >= len(args) {
				return nil, f, fmt.Errorf("--out requires a path")
			}
			i++
			f.out = args[i]
		case strings.HasPrefix(a, "--out="):
			f.out = strings.TrimPrefix(a, "--out=")
		case a == "--target":
			if i+1 >= len(args) {
				return nil, f, fmt.Errorf("--target requires a value")
			}
			i++
			f.target = args[i]
		case strings.HasPrefix(a, "--target="):
			f.target = strings.TrimPrefix(a, "--target=")
		case a == "-h", a == "--help":
			return nil, f, ErrHelp
		case strings.HasPrefix(a, "-"):
			return nil, f, fmt.Errorf("unknown flag %q", a)
		default:
			positional = append(positional, a)
		}
	}
	return positional, f, nil
}

// ErrHelp signals that help was requested.
var ErrHelp = fmt.Errorf("help requested")

func cmdCheck(args []string, stdout, stderr io.Writer) int {
	pos, f, err := parseFlags(args)
	if err == ErrHelp {
		printUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "logreview check: %v\n", err)
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintf(stderr, "usage: logreview check <case.json|case-dir> [--mode auto|brute|shared] [--delta entry:<id>] [--out report.json]\n")
		return 2
	}
	c, err := model.LoadPath(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "logreview check: %v\n", err)
		return 2
	}
	rep := review.AnalyzeWith(c, f.mode)
	if f.target != "" {
		dr, derr := review.ComputeDelta(c, f.target)
		if derr != nil {
			fmt.Fprintf(stderr, "logreview check --delta: %v\n", derr)
			return 2
		}
		rep.Delta = dr
		rep.FinalizeHash()
	}
	data, err := review.Encode(rep)
	if err != nil {
		fmt.Fprintf(stderr, "logreview check: encode report: %v\n", err)
		return 2
	}
	if f.out != "" {
		if err := os.WriteFile(f.out, data, 0o644); err != nil {
			fmt.Fprintf(stderr, "logreview check: write %s: %v\n", f.out, err)
			return 2
		}
	}
	if _, err := stdout.Write(data); err != nil {
		fmt.Fprintf(stderr, "logreview check: write stdout: %v\n", err)
		return 2
	}
	return exitForVerdict(rep.Verdict)
}

func cmdEquiv(args []string, stdout, stderr io.Writer) int {
	pos, f, err := parseFlags(args)
	if err == ErrHelp {
		printUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "logreview equiv: %v\n", err)
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintf(stderr, "usage: logreview equiv <case.json|case-dir> [--out equiv.json]\n")
		return 2
	}
	c, err := model.LoadPath(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "logreview equiv: %v\n", err)
		return 2
	}
	rep := review.AnalyzeWith(c, "shared")
	if rep.Verdict == model.VerdictInconsistent {
		writeJSON(stdout, rep)
		return 2
	}
	if rep.Equivalence == nil {
		fmt.Fprintf(stderr, "logreview equiv: case %q declares fewer than two contract versions\n", c.Name)
		return 2
	}
	data, _ := json.MarshalIndent(rep.Equivalence, "", "  ")
	data = append(data, '\n')
	if f.out != "" {
		if err := os.WriteFile(f.out, data, 0o644); err != nil {
			fmt.Fprintf(stderr, "logreview equiv: write %s: %v\n", f.out, err)
			return 2
		}
	}
	stdout.Write(data)
	if rep.Equivalence.Equivalent {
		return 0
	}
	return 1
}

func cmdDelta(args []string, stdout, stderr io.Writer) int {
	pos, f, err := parseFlags(args)
	if err == ErrHelp {
		printUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "logreview delta: %v\n", err)
		return 2
	}
	if len(pos) != 1 || f.target == "" {
		fmt.Fprintf(stderr, "usage: logreview delta <case.json|case-dir> --target entry:<id>|entry:<contract-key>:<id>|combo:<key>\n")
		return 2
	}
	c, err := model.LoadPath(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "logreview delta: %v\n", err)
		return 2
	}
	dr, err := review.ComputeDelta(c, f.target)
	if err != nil {
		fmt.Fprintf(stderr, "logreview delta: %v\n", err)
		return 2
	}
	data, _ := json.MarshalIndent(dr, "", "  ")
	data = append(data, '\n')
	if f.out != "" {
		if err := os.WriteFile(f.out, data, 0o644); err != nil {
			fmt.Fprintf(stderr, "logreview delta: write %s: %v\n", f.out, err)
			return 2
		}
	}
	stdout.Write(data)
	return 0
}

func cmdSchema(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] != "case" && args[0] != "-h" && args[0] != "--help" {
		fmt.Fprintf(stderr, "usage: logreview schema [case]\n")
		return 2
	}
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		printUsage(stdout)
		return 0
	}
	stdout.Write(schema.CaseSchema())
	return 0
}

func exitForVerdict(v model.Verdict) int {
	switch v {
	case model.VerdictCompliant:
		return 0
	case model.VerdictNonCompliant:
		return 1
	case model.VerdictMissingEvidence:
		return 3
	case model.VerdictInconsistent:
		return 2
	default:
		return 2
	}
}

func writeJSON(w io.Writer, v any) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(w, "{\"encode_error\":%q}\n", err.Error())
		return
	}
	w.Write(append(data, '\n'))
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `logreview — offline Go reviewer for the versioned log-egress contract

Usage:
  logreview check <case.json|case-dir> [--mode auto|brute|shared]
      [--delta entry:<id>[@contract-key] | combo:<key>] [--out <file>]
      Run all checks; exit 0 compliant, 1 non_compliant, 2 rule_inconsistent,
      3 missing_evidence.
  logreview equiv <case.json|case-dir> [--out <file>]
      Prove v1/v2 equivalence of output provenance and retention, or report
      the first divergent contract entry and affected release scope.
      Exit 0 equivalent, 1 divergent, 2 input/rule error.
  logreview delta <case.json|case-dir> --target <declaration> [--out <file>]
      Reuse the shared proof graph and count proof nodes that change after
      deleting one entry or legal-combination declaration.
  logreview schema [case]
      Print the public synthetic JSON Schema (logreview.case/v1).
`)
}
