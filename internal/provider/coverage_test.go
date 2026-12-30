package provider

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/ezintz/terraform-provider-contabo/api"
	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

var update = flag.Bool("update", false, "rewrite api/coverage.md and testdata/uncovered.txt from the code")

const (
	coverageFile  = "../../api/coverage.md"
	uncoveredFile = "testdata/uncovered.txt"
)

// TestEveryOperationIsUsed is what "covers the whole Contabo API" rests on.
// It reads the operations from Contabo's API description and the calls from
// this package's source, and fails when an operation is called by nothing
// unless testdata/uncovered.txt admits to it. That file only ever shrinks: an
// operation Contabo adds later is not in it, so the test fails until the
// operation has a resource or data source.
func TestEveryOperationIsUsed(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(api.Description)
	if err != nil {
		t.Fatal(err)
	}
	callers := callersOfClientMethods(t)
	client := reflect.TypeOf(&contabo.ClientWithResponses{})

	type operation struct{ tag, method, path, id string }
	var operations []operation
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			operations = append(operations, operation{op.Tags[0], method, path, op.OperationID})
		}
	}
	sort.Slice(operations, func(a, b int) bool {
		x, y := operations[a], operations[b]
		if x.tag != y.tag {
			return x.tag < y.tag
		}
		if x.path != y.path {
			return x.path < y.path
		}
		return x.method < y.method
	})

	var report strings.Builder
	report.WriteString("# Which object calls which operation\n\n" +
		"Written by `just coverage` from Contabo's API description and the provider's source; do not edit.\n" +
		"Each operation is followed by the files in `internal/provider` that call it, which are named after the\n" +
		"resource (`_resource`), data source (`_data_source`) or ephemeral resource (`_ephemeral`) they hold.\n")
	var uncovered []string
	lastTag := ""
	for _, op := range operations {
		goName := strings.ToUpper(op.id[:1]) + op.id[1:]
		if _, ok := client.MethodByName(goName + "WithResponse"); !ok {
			t.Errorf("operation %s has no client method %sWithResponse; the generator names it differently than this test assumes", op.id, goName)
			continue
		}
		if op.tag != lastTag {
			fmt.Fprintf(&report, "\n## %s\n\n", op.tag)
			lastTag = op.tag
		}
		files := callers[goName]
		if len(files) == 0 {
			uncovered = append(uncovered, op.id)
			fmt.Fprintf(&report, "- `%s %s` (%s): **not yet used**\n", op.method, op.path, op.id)
			continue
		}
		fmt.Fprintf(&report, "- `%s %s` (%s): %s\n", op.method, op.path, op.id, strings.Join(files, ", "))
	}
	sort.Strings(uncovered)
	fmt.Fprintf(&report, "\n%d of %d operations are used.\n", len(operations)-len(uncovered), len(operations))
	admitted := strings.Join(uncovered, "\n") + "\n"

	if *update {
		if err := os.WriteFile(coverageFile, []byte(report.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(uncoveredFile, []byte(admitted), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	was, _ := os.ReadFile(uncoveredFile)
	listed := map[string]bool{}
	for _, id := range strings.Fields(string(was)) {
		listed[id] = true
	}
	for _, id := range uncovered {
		if !listed[id] {
			t.Errorf("nothing calls operation %s. Give it a resource or data source.", id)
		}
		delete(listed, id)
	}
	for id := range listed {
		t.Errorf("operation %s is used now but still listed in %s. Run `just coverage`.", id, uncoveredFile)
	}
	if current, _ := os.ReadFile(coverageFile); !t.Failed() && string(current) != report.String() {
		t.Errorf("%s is out of date. Run `just coverage`.", coverageFile)
	}
}

// callersOfClientMethods maps the name of each generated client method called
// in this package, without its WithResponse suffix, to the files calling it.
func callersOfClientMethods(t *testing.T) map[string][]string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	callers := map[string][]string{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			selector, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			method, ok := strings.CutSuffix(selector.Sel.Name, "WithResponse")
			if !ok {
				return true
			}
			method = strings.TrimSuffix(method, "WithBody")
			if !seen[method] {
				seen[method] = true
				callers[method] = append(callers[method], "`"+strings.TrimSuffix(name, ".go")+"`")
			}
			return true
		})
	}
	for _, files := range callers {
		sort.Strings(files)
	}
	return callers
}
