package delivery

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

// Refusal's code is a field, so the list of codes learns what it can be from the //apperr:codes line above it. This holds that line to the code* values a requirement is built with: a new one that is not named there would be answered to shoppers and missing from the list
func TestTheRequirementCodesAreAllNamedForTheCodeList(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "requirements.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			if !strings.HasPrefix(name.Name, "code") || i >= len(spec.Values) {
				continue
			}
			if lit, ok := spec.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				v, _ := strconv.Unquote(lit.Value)
				declared = append(declared, v)
			}
		}
		return true
	})
	tree, err := errscan.Scan(".")
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, c := range tree.Codes {
		if c.Dynamic && c.Class == "ClassValidation" {
			named = append(named, c.Code)
		}
	}
	slices.Sort(declared)
	slices.Sort(named)
	if len(declared) < 9 || !slices.Equal(declared, named) {
		t.Errorf("the code* values and the //apperr:codes line on Refusal differ:\n declared %v\n named    %v", declared, named)
	}
}
