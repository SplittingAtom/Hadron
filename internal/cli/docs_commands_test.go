package cli

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The documents name `hadron` commands in many places: the README, the agent
// API reference, the onboarding guide and the in-app docs. The tests in this
// file read the commands off the source of this package and hold the usage
// text and those documents to them, so that a command that was renamed or
// never existed does not stay in a document.

// serverCommands are dispatched in cmd/hadron/main.go, before this package.
var serverCommands = map[string]bool{
	"serve": true, "migrate": true, "mcp-server": true, "keys": true, "project": true, "version": true, "github-sync": true,
}

// undocumentedSubcommands are cases of a subcommand switch that exist only to
// answer with an explanation: the usage text says there is no such command.
var undocumentedSubcommands = map[string]string{
	"gate decide":  "refused: deciding a gate is the owner's",
	"gate approve": "refused: deciding a gate is the owner's",
	"gate reject":  "refused: deciding a gate is the owner's",
}

// packageDir is this package's directory. Other tests change the working
// directory, so the source and the documents are found from this file.
func packageDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot tell where this test file is")
	}
	return filepath.Dir(file)
}

// caseStrings returns the string literals of the case clauses of the first
// switch statement in a function body.
func caseStrings(body *ast.BlockStmt) []string {
	var out []string
	done := false
	ast.Inspect(body, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok || done {
			return !done
		}
		done = true
		for _, stmt := range sw.Body.List {
			for _, expr := range stmt.(*ast.CaseClause).List {
				if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					text, _ := strconv.Unquote(lit.Value)
					out = append(out, text)
				}
			}
		}
		return false
	})
	return out
}

// clientCommands reads this package's source: the commands Run dispatches,
// and for each one that hands its arguments to a function with a switch of
// its own, that function's subcommands.
func clientCommands(t *testing.T) map[string][]string {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), packageDir(t), func(info os.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	funcs := map[string]*ast.FuncDecl{}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Body != nil {
					funcs[fn.Name.Name] = fn
				}
			}
		}
	}
	run := funcs["Run"]
	if run == nil {
		t.Fatal("the package has no Run function")
	}
	commands := map[string][]string{}
	ast.Inspect(run.Body, func(n ast.Node) bool {
		clause, ok := n.(*ast.CaseClause)
		if !ok {
			return true
		}
		var callee string
		ast.Inspect(clause, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && callee == "" {
				if ident, ok := call.Fun.(*ast.Ident); ok && strings.HasPrefix(ident.Name, "cmd") {
					callee = ident.Name
				}
			}
			return true
		})
		for _, expr := range clause.List {
			lit, ok := expr.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			name, _ := strconv.Unquote(lit.Value)
			commands[name] = nil
			if fn := funcs[callee]; fn != nil {
				commands[name] = caseStrings(fn.Body)
			}
		}
		return true
	})
	if len(commands) < 25 || len(commands["lane"]) < 8 || len(commands["gate"]) < 5 {
		t.Fatalf("read %d commands, %d of lane and %d of gate: the source was not read as expected", len(commands), len(commands["lane"]), len(commands["gate"]))
	}
	return commands
}

// usageText is what `hadron` with no arguments prints.
func usageText(t *testing.T) string {
	t.Helper()
	stdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	printUsage()
	w.Close()
	os.Stdout = stdout
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// TestUsageListsEveryCommand: the usage text has a line for every command
// the CLI dispatches, every subcommand, and the commands that run on the
// server.
func TestUsageListsEveryCommand(t *testing.T) {
	usage := usageText(t)
	lines := strings.Split(usage, "\n")
	// The words of the usage lines that start with a command: "  wave
	// start|merged|close <wave>" gives wave the words start, merged and close.
	words := map[string]map[string]bool{}
	for _, line := range lines {
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			continue
		}
		fields := strings.Fields(line)
		if words[fields[0]] == nil {
			words[fields[0]] = map[string]bool{}
		}
		for _, word := range regexp.MustCompile(`[a-z]+`).FindAllString(strings.Join(fields[1:], " "), -1) {
			words[fields[0]][word] = true
		}
	}
	for name := range serverCommands {
		if words[name] == nil {
			t.Errorf("the usage text has no line for the server command %q", name)
		}
	}
	for name, subs := range clientCommands(t) {
		if words[name] == nil {
			t.Errorf("the usage text has no line for the command %q", name)
			continue
		}
		for _, sub := range subs {
			if _, hidden := undocumentedSubcommands[name+" "+sub]; !hidden && !words[name][sub] {
				t.Errorf("the usage text has no line for %q", name+" "+sub)
			}
		}
	}
}

// commandMention is `hadron <command> [<subcommand>]` where a document writes
// a command: at the start of a line, after a backtick or inside $( ).
var commandMention = regexp.MustCompile("(?m)(?:^[ \t]*|`|\\$\\()hadron ([a-z][a-z-]*)(?: ([a-z][a-z-]*))?")

// documentsNamingCommands are read relative to this package.
var documentsNamingCommands = []string{
	"../../README.md",
	"../../CLAUDE.md",
	"../../CHANGELOG.md",
	"../../docs/backup-restore.md",
	"../../docs/project-move.md",
	"../../web/README.md",
	"../../web/src/pages/docs/content.ts",
	"../api/handlers/agent_api.go",
	"../api/handlers/onboarding.go",
	"../api/handlers/ignite.go",
}

// TestDocumentsNameRealCommands: every `hadron ...` command written in a
// document is a command the binary has, and where the command has
// subcommands and the document names one, it is one of them.
func TestDocumentsNameRealCommands(t *testing.T) {
	commands := clientCommands(t)
	checked := 0
	for _, path := range documentsNamingCommands {
		raw, err := os.ReadFile(filepath.Join(packageDir(t), filepath.FromSlash(path)))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		seen := map[string]bool{}
		for _, m := range commandMention.FindAllStringSubmatch(string(raw), -1) {
			name, sub := m[1], m[2]
			if seen[name+" "+sub] {
				continue
			}
			seen[name+" "+sub] = true
			checked++
			subs, client := commands[name]
			if !client && !serverCommands[name] {
				t.Errorf("%s names the command `hadron %s`, which the binary does not have", path, name)
				continue
			}
			if sub == "" || len(subs) == 0 {
				continue
			}
			known := false
			for _, s := range subs {
				known = known || s == sub
			}
			if _, refused := undocumentedSubcommands[name+" "+sub]; !known || refused {
				sort.Strings(subs)
				t.Errorf("%s names `hadron %s %s`, and %s has the subcommands %s", path, name, sub, name, strings.Join(subs, ", "))
			}
		}
	}
	if checked < 60 {
		t.Errorf("checked %d command mentions; the documents were not read as expected", checked)
	}
}
