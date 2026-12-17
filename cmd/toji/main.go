// Command toji is a CLI toolkit for the Open Knowledge Format (OKF).
// It validates, lints, indexes, and inspects OKF bundles.
//
// toji is designed agentic-first: all output is JSON on stdout by default,
// `toji schema` emits a complete machine-readable description of every command,
// and all errors are emitted as JSON envelopes with stable exit codes.
// An external AI agent can discover and drive the entire CLI from that one
// command.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Mokkori-Tom/toji/internal/backlinks"
	"github.com/Mokkori-Tom/toji/internal/bundle"
	"github.com/Mokkori-Tom/toji/internal/cerr"
	"github.com/Mokkori-Tom/toji/internal/cloud"
	"github.com/Mokkori-Tom/toji/internal/concept"
	"github.com/Mokkori-Tom/toji/internal/graph"
	"github.com/Mokkori-Tom/toji/internal/index"
	"github.com/Mokkori-Tom/toji/internal/initbundle"
	"github.com/Mokkori-Tom/toji/internal/search"
	"github.com/Mokkori-Tom/toji/internal/show"
	"github.com/Mokkori-Tom/toji/internal/validate"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// okfMode is set by --okf (any command): the bundle is read as plain OKF,
// as upstream, instead of as a mokuroku (see package mokuroku).
var okfMode bool

func main() {
	args := setOutputMode(os.Args[1:])
	if len(args) == 0 {
		printUsage()
		os.Exit(0)
	}

	cmd := args[0]
	rest := args[1:]
	if cmd != "help" && wantsHelp(rest) {
		printCommandHelp(cmd)
		return
	}

	switch cmd {
	case "version", "--version", "-v":
		outputJSON(map[string]any{"name": "toji", "version": version, "commit": commit, "date": date})
	case "help", "--help", "-h":
		if len(rest) > 0 {
			printCommandHelp(rest[0])
			return
		}
		printUsage()
	case "schema":
		runSchema(rest)
	case "validate":
		runValidate(rest, true)
	case "lint":
		runValidate(rest, false)
	case "index":
		runIndex(rest)
	case "graph":
		runGraph(rest)
	case "list":
		runList(rest)
	case "show":
		runShow(rest)
	case "search":
		runSearch(rest)
	case "init":
		runInit(rest)
	case "new":
		runNew(rest)
	case "toc":
		runToc(rest)
	case "append":
		runAppend(rest)
	case "replace":
		runReplace(rest)
	case "edit":
		runEdit(rest)
	case "completion":
		runCompletion(rest)
	case "__complete":
		runComplete(rest)
	case "backlinks":
		runBacklinks(rest)
	default:
		exitErr(cerr.Usage("unknown command: %s", cmd))
	}
}

const usage = `toji - mokuroku (目録) and Open Knowledge Format toolkit (v%s)

Usage:
  toji <command> [bundle-path]

Output is JSON on stdout when piped (what agents and scripts get) and plain
text on a terminal. --json / --human or TOJI_OUTPUT=json|human force a mode.
Diagnostics go to stderr. The bundle path defaults to $TOJI_BUNDLE, else the
current directory, and is read as a mokuroku (https://github.com/Mokkori-Tom/mokuroku):
each folder's index.md lists its items, one line each. --okf reads it as plain
OKF instead, as validate --strict and lint always do.

Commands:
  schema [command]            Print machine-readable CLI metadata as JSON
  init <bundle>               Create a new empty OKF bundle
  validate [bundle]           Validate a bundle against the OKF spec (--errors-only, --id)
  lint [bundle]               Check recommended fields and style (warnings only)
  index [bundle]              Update index.md files (--dir, --diff, --dry-run, --fill-descriptions)
  list <bundle>               List concepts in the bundle (JSON: first 50, --limit N)
  show <bundle> <concept-id> Show a single concept's full content
  search <bundle> [terms...]  Search concepts by text terms, --tag, --type, --meta, --limit
  new <bundle> <concept-id>   Create a page: from flags and --body (- = stdin) in one call,
                              or open it in $EDITOR on a terminal (see toji new -h)
  edit <bundle> <concept-id>  Open a page in $EDITOR (v in the show pager does the same)
  toc [bundle] <concept-id>   Write a table of contents into a page (--depth, --remove)
  append [bundle] <concept-id> --body <text>|-
                              Add markdown to the end of a page or of a --section
  replace [bundle] <concept-id> --old <text>|- --new <text>|- (or --delete)
                              Change one exact piece of a page (--section, --all,
                              --dry-run, --diff)
  completion zsh|bash         Print a shell completion script (page IDs, tags, types)
  backlinks <bundle> <id>    List concepts that link to a given concept
  graph <bundle>             Print cross-link graph statistics
  version                     Print version

Exit codes:
  0  success
  1  validation error (spec violation, bad input)
  2  filesystem or I/O error
  3  internal error (unexpected)
  4  usage error (missing args, unknown command)

OKF spec: https://github.com/GoogleCloudPlatform/knowledge-catalog/blob/main/okf/SPEC.md
`

func printUsage() {
	fmt.Fprintf(os.Stderr, usage, version)
}

// --- shared helpers ---

func outputJSON(v any) {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: marshal: %v\n", err)
		os.Exit(cerr.ExitCodeInternal)
	}
	fmt.Println(string(out))
}

// exitErr prints a structured JSON error envelope to stdout and exits with
// the mapped exit code.
func exitErr(err error) {
	e := cerr.From(err)
	if e == nil {
		os.Exit(0)
	}
	if !humanOut {
		b, _ := e.ToJSON()
		fmt.Println(string(b))
	}
	fmt.Fprintf(os.Stderr, "error[%s]: %s\n", e.Kind, e.Message)
	if humanOut && e.Hint != "" {
		fmt.Fprintf(os.Stderr, "hint: %s\n", e.Hint)
	}
	os.Exit(e.ExitCode())
}

// rejectFlags returns a usage error when any argument looks like a flag.
// Commands that take no flags call it so a mistyped or unsupported flag is
// reported as a usage mistake rather than being treated as a bundle path
// and failing as I/O (issue #31).
func rejectFlags(cmd string, args []string) *cerr.Error {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return cerr.Usage("unknown %s flag: %s", cmd, a)
		}
	}
	return nil
}

// loadBundle loads the bundle at path. Loading is lenient (see bundle.Load),
// so only a missing or unreadable root fails; files that were skipped are
// named on stderr, and validate reports them as errors.
func loadBundle(path string) (*bundle.Bundle, *cerr.Error) {
	b, err := bundle.Load(path)
	if err != nil {
		return nil, cerr.IO(err, "load bundle %s", path)
	}
	for _, u := range b.Unreadable {
		fmt.Fprintf(os.Stderr, "warning: skipped %s: %v\n", u.Path, u.Err)
	}
	if n := cloud.For(b.Root).Skipped(); n > 0 {
		fmt.Fprintf(os.Stderr, "note: %d cloud-only file(s) left unread so as not to download them (TOJI_CLOUD=read reads them)\n", n)
	}
	return b, nil
}

func mustBundle(cmd string, args []string) *bundle.Bundle {
	if err := rejectFlags(cmd, args); err != nil {
		exitErr(err)
	}
	if len(args) == 0 {
		args = []string{defaultBundle()}
	}
	b, err := loadBundle(args[0])
	if err != nil {
		exitErr(err)
	}
	return b
}

// defaultJSONLimit caps list, search and graph results in JSON output, so an
// agent asking about a large bundle does not fill its context in one call.
// Plain-text output for people is not capped unless --limit is given.
const defaultJSONLimit = 50

// takeLimit removes --limit N from args and returns the remaining args and
// the limit in effect: N if given (0 means no limit), else defaultJSONLimit
// for JSON output and no limit for plain text.
func takeLimit(args []string) ([]string, int) {
	limit := defaultJSONLimit
	if humanOut {
		limit = 0
	}
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] != "--limit" {
			rest = append(rest, args[i])
			continue
		}
		if i+1 >= len(args) {
			exitErr(cerr.Usage("--limit requires a value"))
		}
		n, err := strconv.Atoi(args[i+1])
		if err != nil || n < 0 {
			exitErr(cerr.Usage("--limit must be a number 0 or greater, got %q", args[i+1]))
		}
		limit = n
		i++
	}
	return rest, limit
}

// capped returns the first limit items of s (all of them when limit is 0)
// and whether any were left out.
func capped[T any](s []T, limit int) ([]T, bool) {
	if limit == 0 || len(s) <= limit {
		return s, false
	}
	return s[:limit], true
}

// --- validate / lint ---

func runValidate(args []string, strict bool) {
	// Flags may appear before or after the bundle path
	// (toji validate --format sarif bundle, toji validate bundle --format sarif).
	bundlePath := ""
	format := "json"
	exitZero := false
	strictMode := false
	errorsOnly := false
	var ids []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--strict":
			strictMode = true
		case "--errors-only":
			// lint reports warnings only, so the flag only exists on validate.
			if !strict {
				exitErr(cerr.Usage("unknown lint flag: --errors-only"))
			}
			errorsOnly = true
		case "--id":
			if i+1 >= len(args) {
				exitErr(cerr.Usage("--id requires a concept ID or folder"))
			}
			ids = append(ids, strings.TrimSuffix(strings.TrimSuffix(args[i+1], ".md"), "/"))
			i++
		case "--format":
			if i+1 >= len(args) {
				exitErr(cerr.Usage("--format requires a value"))
			}
			format = args[i+1]
			i++
		case "--exit-zero":
			// lint always exits 0, so the flag only exists on validate.
			if !strict {
				exitErr(cerr.Usage("unknown lint flag: --exit-zero"))
			}
			exitZero = true
		default:
			if strings.HasPrefix(args[i], "-") {
				exitErr(cerr.Usage("unknown %s flag: %s", commandName(strict), args[i]))
			}
			if bundlePath != "" {
				exitErr(cerr.Usage("unexpected argument: %s", args[i]))
			}
			bundlePath = args[i]
		}
	}
	if bundlePath == "" {
		bundlePath = defaultBundle()
	}
	if format != "json" && format != "sarif" {
		exitErr(cerr.Usage("--format must be json or sarif, got %q", format))
	}

	b, lerr := loadBundle(bundlePath)
	if lerr != nil {
		exitErr(lerr)
	}
	// lint and --strict are OKF checks; validate reads a mokuroku.
	r := validate.ValidateWith(b, validate.Options{Strict: strictMode, Mokuroku: strict && !strictMode && !okfMode})

	// lint reports warnings only; validate reports everything, or with
	// --errors-only just the errors. --id narrows both to some pages, and
	// the counts, valid and the exit code then describe those pages alone.
	kept := make([]validate.Finding, 0, len(r.Findings))
	errs, warns := 0, 0
	for _, f := range r.Findings {
		if !strict && f.Severity == validate.SeverityError {
			continue
		}
		if len(ids) > 0 && !matchesID(f.ConceptID, ids) {
			continue
		}
		if f.Severity == validate.SeverityError {
			errs++
		} else {
			warns++
			if errorsOnly {
				continue
			}
		}
		kept = append(kept, f)
	}

	if format == "json" && humanOut {
		printFindings(kept, errs, warns, strict)
	} else if format == "sarif" {
		out, err := validate.SARIF(kept, version)
		if err != nil {
			exitErr(cerr.Internal(err, "marshal sarif"))
		}
		fmt.Println(string(out))
	} else {
		findings := make([]map[string]any, 0, len(kept))
		for _, f := range kept {
			findings = append(findings, map[string]any{
				"concept_id": f.ConceptID,
				"rule":       f.RuleID,
				"severity":   f.Severity.String(),
				"message":    f.Message,
			})
		}

		outputJSON(map[string]any{
			"command":  commandName(strict),
			"bundle":   b.Root,
			"findings": findings,
			"errors":   errs,
			"warnings": warns,
			"valid":    errs == 0,
			"strict":   strictMode,
		})
	}

	if strict && errs > 0 && !exitZero {
		os.Exit(cerr.ExitCodeValidation)
	}
}

// matchesID reports whether a finding's concept ID is one of ids or inside a
// folder named in ids.
func matchesID(conceptID string, ids []string) bool {
	for _, id := range ids {
		if id == "." || conceptID == id || strings.HasPrefix(conceptID, id+"/") {
			return true
		}
	}
	return false
}

func commandName(strict bool) string {
	if strict {
		return "validate"
	}
	return "lint"
}

// --- index ---

func runIndex(args []string) {
	opt := index.Options{Mokuroku: !okfMode}
	var pos []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--dry-run":
			opt.DryRun = true
		case "--fill-descriptions":
			opt.FillDescriptions = true
		case "--diff":
			opt.Diff = true
		case "--dir":
			if i+1 >= len(args) {
				exitErr(cerr.Usage("--dir requires a folder"))
			}
			opt.Dirs = append(opt.Dirs, args[i+1])
			i++
		default:
			if strings.HasPrefix(a, "-") {
				exitErr(cerr.Usage("unknown index flag: %s", a))
			}
			pos = append(pos, a)
		}
	}
	if len(pos) > 1 {
		exitErr(cerr.Usage("unexpected argument: %s (one bundle; folders go in --dir)", pos[1]))
	}
	if len(pos) == 0 {
		pos = []string{defaultBundle()}
	}
	root := pos[0]
	// Load before writing anything so a bundle that does not parse (issue
	// #27) is reported by name instead of being half-indexed.
	b, lerr := loadBundle(root)
	if lerr != nil {
		exitErr(lerr)
	}
	res, err := index.Generate(root, opt)
	if err != nil {
		var de *index.DirError
		if errors.As(err, &de) {
			exitErr(cerr.Validation("--dir: %s", de))
		}
		exitErr(cerr.IO(err, "generate index in %s", root))
	}

	indexes := make([]map[string]any, 0, len(res.Indexes))
	counts := map[string]int{"created": 0, "updated": 0, "unchanged": 0}
	var noDesc []string
	for _, ir := range res.Indexes {
		counts[ir.Status]++
		if !ir.HasDescription {
			noDesc = append(noDesc, ir.Dir)
		}
		m := map[string]any{
			"path":            ir.Path,
			"dir":             ir.Dir,
			"status":          ir.Status,
			"entries":         ir.Entries,
			"has_description": ir.HasDescription,
		}
		if opt.Diff && ir.Diff != "" {
			m["diff"] = ir.Diff
		}
		indexes = append(indexes, m)
	}
	if humanOut && opt.Diff {
		for _, ir := range res.Indexes {
			fmt.Print(ir.Diff)
		}
		fmt.Fprintf(os.Stderr, "%d created, %d updated, %d unchanged%s\n",
			counts["created"], counts["updated"], counts["unchanged"], map[bool]string{true: " (dry run)"}[opt.DryRun])
		return
	}
	if noDesc == nil {
		noDesc = []string{}
	}
	if res.Filled == nil {
		res.Filled = []string{}
	}
	outputJSON(map[string]any{
		"command":             "index",
		"bundle":              b.Root,
		"dry_run":             opt.DryRun,
		"indexes":             indexes,
		"created":             counts["created"],
		"updated":             counts["updated"],
		"unchanged":           counts["unchanged"],
		"missing_description": noDesc,
		"filled_descriptions": res.Filled,
	})
}

// --- graph ---

func runGraph(args []string) {
	args, limit := takeLimit(args)
	b := mustBundle("graph", args)
	g := graph.Build(b)
	s := g.Stats()

	density := 0.0
	if s.NodeCount > 1 && s.EdgeCount > 0 {
		density = float64(s.EdgeCount) / float64(s.NodeCount*(s.NodeCount-1)) * 100
	}

	nodes := make([]map[string]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		nodes = append(nodes, map[string]string{"id": n.ID, "type": n.Type})
	}
	edges := make([]map[string]string, 0, len(g.Edges))
	for _, e := range g.Edges {
		edges = append(edges, map[string]string{"from": e.From, "to": e.To})
	}

	nodes, nodesCut := capped(nodes, limit)
	edges, edgesCut := capped(edges, limit)

	outputJSON(map[string]any{
		"command":       "graph",
		"bundle":        b.Root,
		"nodes":         nodes,
		"edges":         edges,
		"truncated":     nodesCut || edgesCut,
		"node_count":    s.NodeCount,
		"edge_count":    s.EdgeCount,
		"isolated":      s.IsolatedNodes,
		"max_backlinks": s.MaxBacklinks,
		"density_pct":   density,
	})
}

// --- list ---

func runList(args []string) {
	args, limit := takeLimit(args)
	b := mustBundle("list", args)
	shown, truncated := capped(b.Concepts, limit)
	if humanOut {
		printConcepts(shown, len(b.Concepts))
		return
	}

	concepts := make([]map[string]string, 0, len(shown))
	for _, c := range shown {
		concepts = append(concepts, map[string]string{
			"id":         c.ID,
			"type":       c.Frontmatter.Type,
			"title":      c.DisplayTitle(),
			"status":     c.Frontmatter.EffectiveStatus(),
			"trust_tier": c.Frontmatter.TrustTier(),
		})
	}

	outputJSON(map[string]any{
		"command":   "list",
		"bundle":    b.Root,
		"concepts":  concepts,
		"count":     len(b.Concepts),
		"returned":  len(shown),
		"truncated": truncated,
	})
}

// --- show ---

func runShow(args []string) {
	raw, noPager := false, false
	var pos []string
	for _, a := range args {
		switch a {
		case "--raw":
			raw = true
		case "--no-pager":
			noPager = true
		default:
			pos = append(pos, a)
		}
	}
	args = pos
	if err := rejectFlags("show", args); err != nil {
		exitErr(err)
	}
	if len(args) == 1 {
		args = []string{defaultBundle(), args[0]}
	}
	if len(args) < 2 {
		exitErr(cerr.Usage("usage: toji show [bundle] <concept-id | file.md>"))
	}
	var c *concept.Concept
	root := args[0]
	if isMarkdownFile(args[1]) {
		// A path to an existing file is read directly, without loading the
		// rest of the bundle.
		var err error
		if c, err = show.File(args[1], root); err != nil {
			exitErr(cerr.Validation("%s", err))
		}
		root, _ = filepath.Abs(root)
	} else {
		b := mustBundle("show", args[:1])
		var err error
		if c, err = show.Show(b, strings.TrimSuffix(args[1], ".md")); err != nil {
			exitErr(cerr.Validation("%s", err))
		}
		root = b.Root
	}
	if humanOut {
		printConcept(c, root, raw, noPager)
		return
	}

	var tags []string
	if c.Frontmatter.Tags != nil {
		tags = c.Frontmatter.Tags
	}

	fm := c.Frontmatter
	out := map[string]any{
		"id":          c.ID,
		"path":        c.Path,
		"type":        fm.Type,
		"title":       c.DisplayTitle(),
		"description": fm.Description,
		"resource":    fm.Resource,
		"tags":        tags,
		"body":        c.Body,
		// Trust and lifecycle (OKF v0.2 §5): always present so agents can
		// branch on them without probing for key existence.
		"status":     fm.EffectiveStatus(),
		"trust_tier": fm.TrustTier(),
		"stale":      fm.IsStale(time.Now()),
	}
	if fm.Generated != nil {
		out["generated"] = map[string]any{"by": fm.Generated.By, "at": fm.Generated.At}
	}
	if len(fm.Verified) > 0 {
		verified := make([]map[string]any, 0, len(fm.Verified))
		for _, v := range fm.Verified {
			verified = append(verified, map[string]any{"by": v.By, "at": v.At})
		}
		out["verified"] = verified
	}
	if fm.StaleAfter != "" {
		out["stale_after"] = fm.StaleAfter
	}
	if len(fm.Sources) > 0 {
		sources := make([]map[string]any, 0, len(fm.Sources))
		for _, s := range fm.Sources {
			src := map[string]any{"resource": s.Resource}
			if s.ID != "" {
				src["id"] = s.ID
			}
			if s.Title != "" {
				src["title"] = s.Title
			}
			if s.Author != "" {
				src["author"] = s.Author
			}
			if s.UsageCount != nil {
				src["usage_count"] = *s.UsageCount
			}
			if s.LastModified != "" {
				src["last_modified"] = s.LastModified
			}
			if s.UsageWindow != nil {
				src["usage_window"] = map[string]string{"from": s.UsageWindow.From, "to": s.UsageWindow.To}
			}
			sources = append(sources, src)
		}
		out["sources"] = sources
	}
	if fm.UsageWindow != nil {
		out["usage_window"] = map[string]string{"from": fm.UsageWindow.From, "to": fm.UsageWindow.To}
	}
	// Attested Computation contract (OKF v0.2 §10).
	if fm.Runtime != "" {
		out["runtime"] = fm.Runtime
	}
	if len(fm.Parameters) > 0 {
		params := make([]map[string]any, 0, len(fm.Parameters))
		for _, p := range fm.Parameters {
			params = append(params, map[string]any{"name": p.Name, "type": p.Type, "required": p.Required})
		}
		out["parameters"] = params
	}
	if fm.Computation != "" {
		out["computation"] = fm.Computation
	}
	if fm.Executor != nil {
		out["executor"] = map[string]any{"resource": fm.Executor.Resource, "receipt": fm.Executor.Receipt}
	}
	if fm.Attester != nil {
		out["attester"] = map[string]any{"resource": fm.Attester.Resource}
	}

	outputJSON(map[string]any{
		"command": "show",
		"bundle":  root,
		"concept": out,
	})
}

// --- search ---

func runSearch(args []string) {
	args, limit := takeLimit(args)
	f := search.Filters{Mokuroku: !okfMode}
	var pos []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--tag":
			if i+1 >= len(args) {
				exitErr(cerr.Usage("--tag requires a value"))
			}
			f.Tag = args[i+1]
			i++
		case "--type":
			if i+1 >= len(args) {
				exitErr(cerr.Usage("--type requires a value"))
			}
			f.Type = args[i+1]
			i++
		case "--text":
			if i+1 >= len(args) {
				exitErr(cerr.Usage("--text requires a value"))
			}
			f.Text = args[i+1]
			i++
		case "--meta":
			f.Meta = true
		default:
			if strings.HasPrefix(args[i], "-") {
				exitErr(cerr.Usage("unknown search flag: %s", args[i]))
			}
			pos = append(pos, args[i])
		}
	}

	// The first positional argument is the bundle when it is a directory or
	// is written as a path; otherwise every positional is a search term and
	// the default bundle is searched.
	bundlePath := defaultBundle()
	if len(pos) > 0 && (isDir(pos[0]) || looksLikePath(pos[0])) {
		bundlePath, pos = pos[0], pos[1:]
	}
	f.Terms = pos

	b, lerr := loadBundle(bundlePath)
	if lerr != nil {
		exitErr(lerr)
	}

	hits := search.Find(b, f)
	shown, truncated := capped(hits, limit)
	if humanOut {
		printHits(shown, f.FoldedTerms(), len(hits))
		return
	}
	concepts := make([]map[string]any, 0, len(shown))
	for _, h := range shown {
		r := map[string]any{
			"id":    h.Concept.ID,
			"type":  h.Concept.Frontmatter.Type,
			"title": h.Concept.DisplayTitle(),
		}
		if f.Meta || h.Summary != "" {
			r["description"] = h.Summary
		}
		if h.Concept.File {
			// Not a page: show cannot open it, the path can.
			r["file"] = true
			r["path"] = h.Concept.Path
		}
		if h.Lines != nil {
			lines := h.Lines
			if len(lines) > maxJSONLines {
				lines = lines[:maxJSONLines]
			}
			r["matches"] = lines
			r["match_count"] = len(h.Lines)
		}
		concepts = append(concepts, r)
	}

	outputJSON(map[string]any{
		"command":   "search",
		"bundle":    b.Root,
		"filters":   f,
		"results":   concepts,
		"count":     len(hits),
		"returned":  len(shown),
		"truncated": truncated,
	})
}

// maxJSONLines caps the matching lines reported per search result.
const maxJSONLines = 5

// defaultBundle is the bundle used when a command is given none.
func defaultBundle() string {
	if b := env("BUNDLE"); b != "" {
		return b
	}
	return "."
}

// env reads the TOJI_<name> environment variable, falling back to OKF_<name>,
// the name the tool's settings had while it was called okf.
func env(name string) string {
	if v := os.Getenv("TOJI_" + name); v != "" {
		return v
	}
	return os.Getenv("OKF_" + name)
}

// isMarkdownFile reports whether p names an existing regular .md file.
func isMarkdownFile(p string) bool {
	info, err := os.Stat(p) //nolint:gosec // the user's own path argument
	return err == nil && info.Mode().IsRegular() && strings.HasSuffix(strings.ToLower(p), ".md")
}

func isDir(p string) bool {
	info, err := os.Stat(p) //nolint:gosec // the user's own path argument
	return err == nil && info.IsDir()
}

// looksLikePath reports whether arg is written as a filesystem path, so a
// mistyped bundle path is reported as missing instead of searched for.
func looksLikePath(arg string) bool {
	return strings.ContainsRune(arg, '/') || strings.HasPrefix(arg, ".") || strings.HasPrefix(arg, "~")
}

// --- init ---

func runInit(args []string) {
	if err := rejectFlags("init", args); err != nil {
		exitErr(err)
	}
	if len(args) == 0 {
		exitErr(cerr.Usage("usage: toji init <bundle-path>"))
	}
	dir := args[0]
	if err := initbundle.Create(dir); err != nil {
		exitErr(cerr.IO(err, "create bundle %s", dir))
	}

	var created []string
	for _, sub := range []string{"tables", "datasets", "playbooks"} {
		created = append(created, sub+"/")
	}

	outputJSON(map[string]any{
		"command":   "init",
		"bundle":    dir,
		"created":   created,
		"index":     "index.md",
		"gitignore": ".gitignore",
	})
}

// --- backlinks ---

func runBacklinks(args []string) {
	if err := rejectFlags("backlinks", args); err != nil {
		exitErr(err)
	}
	if len(args) == 1 {
		args = []string{defaultBundle(), args[0]}
	}
	if len(args) < 2 {
		exitErr(cerr.Usage("usage: toji backlinks [bundle] <concept-id>"))
	}
	b := mustBundle("backlinks", args[:1])
	conceptID := strings.TrimSuffix(args[1], ".md")
	links := backlinks.Backlinks(b, conceptID)
	if humanOut {
		printIDs(links)
		return
	}

	if links == nil {
		links = []string{} // emit empty array, not null
	}

	outputJSON(map[string]any{
		"command":    "backlinks",
		"bundle":     b.Root,
		"concept_id": conceptID,
		"backlinks":  links,
		"count":      len(links),
	})
}

// --- schema ---

// schemaFlag describes a single flag for machine consumption.
type schemaFlag struct {
	Name        string `json:"name"`
	Short       string `json:"short,omitempty"`
	Type        string `json:"type"`
	Default     string `json:"default"`
	Description string `json:"description"`
}

// schemaArg describes a positional argument.
type schemaArg struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

// schemaCommand describes a single CLI command for machine consumption.
type schemaCommand struct {
	Name      string       `json:"name"`
	Short     string       `json:"short"`
	Long      string       `json:"long,omitempty"`
	Flags     []schemaFlag `json:"flags"`
	Args      []schemaArg  `json:"args"`
	Stdout    string       `json:"stdout"`
	ExitCodes []int        `json:"exit_codes"`
}

// schemaRoot is the top-level schema output.
type schemaRoot struct {
	Name        string             `json:"name"`
	Version     string             `json:"version"`
	Description string             `json:"description"`
	Commands    []schemaCommand    `json:"commands"`
	ExitCodes   []cerr.ExitCodeDoc `json:"exit_codes"`
}

func runSchema(args []string) {
	// `toji schema <command>` describes a single command.
	if len(args) > 0 {
		cmd := findSchemaCommand(args[0])
		if cmd == nil {
			exitErr(cerr.Usage("unknown command %q", args[0]))
		}
		outputJSON(cmd)
		return
	}
	outputJSON(buildSchemaRoot())
}

func buildSchemaRoot() schemaRoot {
	return schemaRoot{
		Name:        "toji",
		Version:     version,
		Description: "Go CLI for a mokuroku: folders whose index.md lists every item, one line each (https://github.com/Mokkori-Tom/mokuroku); --okf on any command reads the bundle as plain Open Knowledge Format (OKF)",
		Commands:    allSchemaCommands(),
		ExitCodes:   cerr.ExitCodeDocs,
	}
}

func allSchemaCommands() []schemaCommand {
	return []schemaCommand{
		{
			Name:      "schema",
			Short:     "Print machine-readable CLI metadata as JSON",
			Long:      "Outputs a JSON document describing every command, its flags, arguments, output format, and exit codes. Pass a command name to describe just that command.",
			Args:      []schemaArg{{Name: "command", Required: false}},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeUsage},
		},
		{
			Name:      "init",
			Short:     "Create a new empty OKF bundle",
			Long:      "Creates a bundle directory with standard subdirectories (tables, datasets, playbooks), a root index.md, and a .gitignore. Fails if the directory already exists.",
			Args:      []schemaArg{{Name: "bundle", Required: true}},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "validate",
			Short: "Check each folder against its index.md (mokuroku); --okf for the OKF spec",
			Long:  "Reads the bundle as a mokuroku (https://github.com/Mokkori-Tom/mokuroku) and compares every folder with its index.md, reporting as errors (rule mokuroku/*): an item with no line in its folder's index.md (unlisted), a folder with items but no index.md (no-index), a line linking to nothing (missing), a note: or src: naming nothing (pair), and a +name or @name that does not occur in the parent folder's index.md (symbol; the bundle folder itself is free). Frontmatter is optional and not checked beyond broken YAML. Only index.md and log.md are read, never the items. With --okf or --strict it checks OKF instead: Checks every concept against OKF v0.2: required frontmatter (type), recommended fields (title, description, tags), non-empty body, valid cross-links, the provenance/trust/lifecycle families (sources, generated, verified, status, stale_after), the Attested Computation contract (runtime, parameters, computation, executor, attester), reserved-file structure (index.md, log.md), and legacy v0.1 constructs (timestamp, # Citations). Every finding carries a stable rule ID (okf/<family>/<check>). With --format sarif, stdout is a SARIF 2.1.0 document for CI code scanning. Exits 1 if any errors are found, unless --exit-zero is set. JSON output: findings is the list (concept_id, rule, severity, message); errors and warnings are counts; valid is true when there are no errors. By default notes without frontmatter or type get a single warning and [[wikilinks]] are not checked, so a plain Obsidian vault validates; --strict answers whether the bundle is correct OKF.",
			Flags: []schemaFlag{
				{Name: "strict", Type: "bool", Default: "false", Description: "check as OKF only: notes without frontmatter or type are errors with the full field checks, and [[wikilinks]] are reported. By default such notes get one warning and wikilinks are not checked"},
				{Name: "format", Type: "string", Default: "json", Description: "output format: json or sarif (SARIF 2.1.0)"},
				{Name: "exit-zero", Type: "bool", Default: "false", Description: "always exit 0, even when errors are found (for CI steps that upload findings after the run)"},
				{Name: "errors-only", Type: "bool", Default: "false", Description: "list only the errors; warnings are still counted"},
				{Name: "id", Type: "string", Default: "", Description: "only findings for this concept ID, or for the pages under this folder; may be repeated. errors, warnings, valid and the exit code then cover those pages alone"},
			},
			Args:      []schemaArg{{Name: "bundle", Required: false}},
			Stdout:    "json|sarif",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "lint",
			Short: "Check recommended OKF fields and style (warnings only)",
			Long:  "Always an OKF check, as validate --okf: Same checks as validate but only emits warnings - errors are suppressed. Findings carry the same stable rule IDs, and --format sarif emits SARIF 2.1.0. Exits 0 even with warnings. JSON output: findings is the list; warnings is a count.",
			Flags: []schemaFlag{
				{Name: "strict", Type: "bool", Default: "false", Description: "check as OKF only: notes without frontmatter or type are errors with the full field checks, and [[wikilinks]] are reported. By default such notes get one warning and wikilinks are not checked"},
				{Name: "format", Type: "string", Default: "json", Description: "output format: json or sarif (SARIF 2.1.0)"},
				{Name: "id", Type: "string", Default: "", Description: "only findings for this concept ID, or for the pages under this folder; may be repeated"},
			},
			Args:      []schemaArg{{Name: "bundle", Required: false}},
			Stdout:    "json|sarif",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "index",
			Short: "Update index.md files (mokuroku: lines already written are kept)",
			Long:  "Adds a line for each item that has none, in every folder (a folder of files only included), and never rewrites a line already written: in a mokuroku the line holds the summary. A new page's line takes its frontmatter description; other new lines have no summary until one is written. With --okf, as for OKF: Writes or updates index.md in every directory that has pages, folders of pages, or an index.md already (OKF §6). Hand-written parts are kept: the heading and the paragraph under it, which describes the folder, and any section that is not a plain list of links. The link lists are rebuilt: folders (summary: the paragraph at the top of the folder's own index.md), pages (summary: the frontmatter description) and other files, as '- [name](./target) - summary'; a summary already in the index is kept where the page or folder gives none. Section headings follow the ones the bundle already uses. JSON output: indexes (path, dir, status created|updated|unchanged, entries, has_description), counts, missing_description (folders whose index has no paragraph to write by hand), filled_descriptions. --dry-run reports without writing. --dir limits the run to the named folders (each on its own, not its subfolders), so adding one page touches one index. --diff adds a unified diff to each changed index (diff in JSON; on a terminal the diffs are printed). A folder's paragraph counts only when it has text: list items and lines of bare markup are skipped. Links already in an index keep their text and target as written, and a change in the final newline alone is not a change. --fill-descriptions copies the index summary into the frontmatter description of pages that have none (summaries ending in … are skipped as truncated).",
			Flags: []schemaFlag{
				{Name: "dir", Type: "string", Default: "", Description: "bundle-relative folder to update (\".\" is the root); may be repeated. Without it every folder is updated"},
				{Name: "diff", Type: "bool", Default: "false", Description: "include a unified diff of each changed index; combine with --dry-run to preview"},
				{Name: "dry-run", Type: "bool", Default: "false", Description: "report what would change; write nothing"},
				{Name: "fill-descriptions", Type: "bool", Default: "false", Description: "add description to pages that lack one, from their index entry"},
			},
			Args:      []schemaArg{{Name: "bundle", Required: false}},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:      "list",
			Short:     "List all concepts in the bundle",
			Long:      "Lists concept documents with their ID, type, title, lifecycle status, and trust tier (unverified, machine-confirmed, or human-reviewed). JSON output is capped at 50 concepts unless --limit is given; count is the total and truncated tells whether some were left out, so narrow with toji search instead of raising the limit.",
			Flags:     []schemaFlag{{Name: "limit", Type: "int", Default: "50 when JSON, none for plain text", Description: "return at most N results; 0 returns all. count is always the full total, and truncated is true when results were left out"}},
			Args:      []schemaArg{{Name: "bundle", Required: false}},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "show",
			Short: "Show a single page's full content",
			Flags: []schemaFlag{
				{Name: "raw", Type: "bool", Default: "false", Description: "human output only: print the markdown body as written instead of rendering it"},
				{Name: "no-pager", Type: "bool", Default: "false", Description: "human output only: do not page long output through $TOJI_PAGER / $PAGER / less"},
			},
			Long: "The page may also be a folder's index.md, named <folder>/index (index for the root), or the log, named log. On a terminal the page is rendered and long pages open in a pager; with less, press v to open the page's file in the editor. Accepts a concept ID or a path to an existing .md file; a file path is read directly without loading the rest of the bundle, and a file without frontmatter is shown with empty frontmatter. Returns the concept's ID, file path, frontmatter (type, title, description, resource, tags), trust and lifecycle state (status, trust_tier, stale, generated, verified, stale_after), provenance (sources, usage_window), the Attested Computation contract when present (runtime, parameters, computation, executor, attester), and markdown body as JSON.",
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "concept-id", Required: true},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "search",
			Short: "Search by text, symbol, tag or type; index.md lines and non-page files included",
			Long:  "Matches each item's index.md line as well as page titles and bodies, and returns files that are not pages too (\"file\": true, with path; show cannot open them). A term written as a symbol (+name, @name, key:value) matches a whole symbol of the line; --tag also matches +tag and --type also matches type:value. Each result carries its index line as description. Otherwise as for OKF (--okf turns the index lines and files off): Filters concepts in a bundle by tag (--tag), frontmatter type (--type), or full-text search in title, description, and body (positional terms and/or --text). Positional terms are split on whitespace (including the full-width space); --text is matched as one phrase. Text matching is substring-based, so it works for languages written without spaces such as Japanese; it ignores case, full-width/half-width ASCII, and katakana/hiragana. Multiple terms and filters are AND-combined. With text terms, results are ranked (title matches first, then by number of matching lines) and each carries up to 5 matching body lines with file line numbers (matches) and the total (match_count). The first positional argument is taken as the bundle when it is a directory or contains a slash; otherwise the bundle is $TOJI_BUNDLE or the current directory. With no filters, returns all concepts. With --meta, text terms are matched only against the title, frontmatter description, tags, and the line of an index.md that links to the page; the body is not searched, and each result carries a description (the frontmatter description, else that index line) instead of matches. JSON output is capped at 50 results unless --limit is given; count is the total and truncated tells whether some were left out.",
			Flags: []schemaFlag{
				{Name: "tag", Type: "string", Default: "", Description: "filter by tag (case-insensitive)"},
				{Name: "type", Type: "string", Default: "", Description: "filter by frontmatter type (case-insensitive)"},
				{Name: "text", Type: "string", Default: "", Description: "full-text search in title, description, and body (case-insensitive)"},
				{Name: "meta", Type: "bool", Default: "false", Description: "match terms against title, description, tags and index.md entries only, not the body; results carry description instead of matches"},
				{Name: "limit", Type: "int", Default: "50 when JSON, none for plain text", Description: "return at most N results; 0 returns all. count is always the full total, and truncated is true when results were left out"},
			},
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "terms", Required: false},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "new",
			Short: "Create a new concept page",
			Long:  "Writes <bundle>/<concept-id>.md with OKF frontmatter (type, title, description and tags, empty unless given, optional status, generated.by/at from $TOJI_AUTHOR or human:$USER) and either a title heading or, with --body, the given markdown. One call creates a finished page: toji new notes/x --type Note --title X --description ... --tag a,b --body - --index < body.md. The JSON output includes index: the page's folder (dir) and whether its index.md still has to list the page (stale, with the update command and a hint); --index rebuilds that one folder's index in the same call (updated). Never overwrites: an existing file is a validation error. On a terminal the page is then opened in $VISUAL/$EDITOR unless --no-edit is given; otherwise it prints JSON with the new path. With one positional argument the bundle is $TOJI_BUNDLE or the current directory.",
			Flags: []schemaFlag{
				{Name: "title", Type: "string", Default: "<last segment of concept-id>", Description: "concept title"},
				{Name: "type", Type: "string", Default: defaultNewType, Description: "frontmatter type"},
				{Name: "tag", Type: "string", Default: "", Description: "comma-separated tags; may be repeated"},
				{Name: "description", Type: "string", Default: "", Description: "one-line description"},
				{Name: "status", Type: "string", Default: "", Description: "lifecycle status: draft, stable, or deprecated"},
				{Name: "body", Type: "string", Default: "", Description: "page body as markdown, written as given (no title heading is added); - reads it from stdin. A frontmatter block at its top is merged into the page's frontmatter (flags win over it), so any extra keys can be set. Implies --no-edit"},
				{Name: "template", Type: "string", Default: "", Description: "start from a template: a name looked up in $TOJI_TEMPLATES, <bundle>/Templates or <bundle>/templates, or a path. Placeholders {{title}}, {{date}}, {{time}}, {{date:YYYY-MM-DD}}, {{date+1d:...}} (d, w, M, y) are filled in; dates are relative to the page's date when its title is YYYY-MM-DD, else to now. Its frontmatter is merged like --body's (template < --body < flags), and --body is appended after it"},
				{Name: "no-edit", Type: "bool", Default: "false", Description: "do not open an editor"},
				{Name: "index", Type: "bool", Default: "false", Description: "also rebuild the index.md of the page's folder (like toji index --dir <folder>), so the new page is listed"},
			},
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "concept-id", Required: true},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "backlinks",
			Short: "List concepts that link to a given concept",
			Long:  "Returns the IDs of all concepts in the bundle that contain a markdown link to the specified concept. Deduplicates multiple links from the same source.",
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "concept-id", Required: true},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:      "graph",
			Short:     "Print cross-link graph statistics",
			Long:      "Builds the directed cross-link graph from concept markdown links and prints nodes, edges, and summary statistics. The statistics always cover the whole graph; the nodes and edges lists are each capped at 50 unless --limit is given, with truncated set when either was cut.",
			Flags:     []schemaFlag{{Name: "limit", Type: "int", Default: "50 when JSON, none for plain text", Description: "return at most N nodes and N edges; 0 returns all. The counts and statistics are always for the whole graph"}},
			Args:      []schemaArg{{Name: "bundle", Required: false}},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "toc",
			Short: "Write a table of contents into a page",
			Long:  "Lists the page's headings as links and writes the list between <!-- toc --> and <!-- /toc --> markers, under the title heading when the page has no markers yet; running it again rebuilds the list in place. A single level-1 heading is the title and is left out; when the page uses several level-1 headings they are listed. Headings up to --depth (default 3), outside code fences, not marked <!-- omit in toc --> and not titling the table itself (目次, Contents) are listed; links use GitHub-style fragments (lower case, punctuation dropped, spaces to hyphens, letters of any script kept). Accepts a concept ID or a path to an .md file. --remove takes the markers and the list out. --dry-run reports without writing. JSON output: id, path, status (inserted|updated|unchanged|removed), headings (level, text, slug, line).",
			Flags: []schemaFlag{
				{Name: "depth", Type: "int", Default: "3", Description: "deepest heading level listed (1-6)"},
				{Name: "remove", Type: "bool", Default: "false", Description: "remove the table of contents and its markers"},
				{Name: "dry-run", Type: "bool", Default: "false", Description: "report what would change; write nothing"},
			},
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "concept-id", Required: true},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "append",
			Short: "Add markdown to the end of a page or of a section",
			Long:  "The page may also be a folder's index.md, named <folder>/index (index for the root), or the log, named log. Adds the --body markdown to an existing page without changing what is there: at the end of the page, or with --section at the end of the section under that heading (before the next heading of the same or a higher level, so its subsections stay inside). The heading is matched by its text, ignoring leading #s, case and runs of spaces; headings in code fences and the frontmatter do not count, and a heading that is missing or appears twice is an error that names the choices. The block is set off by one blank line on each side. This is how an agent adds a related link or a follow-up to a page it did not create, where toji new would refuse and toji edit needs a terminal. Accepts a concept ID or a path to an .md file. --dry-run reports without writing. JSON output: id, path, section, line (1-based line where the block starts), dry_run.",
			Flags: []schemaFlag{
				{Name: "body", Type: "string", Default: "", Description: "markdown to add (required); - reads it from stdin"},
				{Name: "section", Type: "string", Default: "", Description: "heading text of the section to add to; without it the block goes at the end of the page"},
				{Name: "dry-run", Type: "bool", Default: "false", Description: "report where the block would go; write nothing"},
			},
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "concept-id", Required: true},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "replace",
			Short: "Change one exact piece of a page",
			Long:  "The page may also be a folder's index.md, named <folder>/index (index for the root), or the log, named log. Replaces the --old text of an existing page with the --new text, or with --delete removes it. The old text is matched exactly (CRLF line endings count as LF) and must occur exactly once in the page, or with --section once in the section under that heading (the heading line and its body up to the next heading of the same or a higher level; matched like toji append). No occurrence is an error that says whether the text occurs outside the section or differs only in spaces or line breaks; several occurrences are an error that lists their lines, unless --all replaces every one. Deleting whole lines removes their line breaks too, so no blank line is left. A page whose frontmatter parsed before the change must still parse after it; otherwise nothing is written. One of --old and --new may be - to read stdin (a trailing line break is dropped). This is how an agent fixes or removes a line of a page it did not create, where toji append can only add and toji edit needs a terminal. Accepts a concept ID or a path to an .md file. --dry-run reports without writing; --diff adds a unified diff of the change. JSON output: id, path, section, count, lines (1-based lines where the occurrences started), deleted, dry_run, and diff with --diff.",
			Flags: []schemaFlag{
				{Name: "old", Type: "string", Default: "", Description: "exact text to find (required); - reads it from stdin"},
				{Name: "new", Type: "string", Default: "", Description: "text to put in its place (required unless --delete); - reads it from stdin"},
				{Name: "delete", Type: "bool", Default: "false", Description: "remove the old text instead of replacing it"},
				{Name: "section", Type: "string", Default: "", Description: "heading text of the section to search in; without it the whole page is searched"},
				{Name: "all", Type: "bool", Default: "false", Description: "replace every occurrence instead of requiring exactly one"},
				{Name: "dry-run", Type: "bool", Default: "false", Description: "report what would change; write nothing"},
				{Name: "diff", Type: "bool", Default: "false", Description: "include a unified diff of the change"},
			},
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "concept-id", Required: true},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:  "edit",
			Short: "Open a page in $EDITOR",
			Long:  "Opens the page's file in $VISUAL, $EDITOR, or the first of nvim, vim, vi, nano. Accepts a concept ID or a path to an .md file. Without a terminal (agents, pipes) nothing is opened and the page's path is printed as JSON (opened: false). Inside toji show's pager (less), pressing v opens the shown page the same way.",
			Args: []schemaArg{
				{Name: "bundle", Required: false},
				{Name: "concept-id", Required: true},
			},
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeValidation, cerr.ExitCodeIO, cerr.ExitCodeUsage},
		},
		{
			Name:      "completion",
			Short:     "Print a shell completion script",
			Long:      "Prints a zsh or bash completion script that completes commands, flags, page IDs (show, backlinks), folders (new), tags (--tag) and types (--type) from the bundle in $TOJI_BUNDLE or the current directory. Load it with: source <(toji completion zsh).",
			Args:      []schemaArg{{Name: "shell", Required: true}},
			Stdout:    "text",
			ExitCodes: []int{cerr.ExitCodeOK, cerr.ExitCodeUsage},
		},
		{
			Name:      "version",
			Short:     "Print version",
			Stdout:    "json",
			ExitCodes: []int{cerr.ExitCodeOK},
		},
	}
}

func findSchemaCommand(name string) *schemaCommand {
	for _, c := range allSchemaCommands() {
		if c.Name == name {
			return &c
		}
	}
	return nil
}
