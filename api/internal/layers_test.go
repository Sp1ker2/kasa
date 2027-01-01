package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// The architecture, as a test. Each module may import only the modules
// named here; a shortcut across the layers fails the build, not a review.
//
//	app       puts everything together
//	checkout  the one place where an order, a payment, tickets and the
//	          ledger meet
//	catalog, orders, payments, tickets, ledger   do not know each other
//	tenancy, identity, audit                     who is asking
//	platform/*                                   knows nothing about tickets
var allowed = map[string][]string{
	"app":      {"checkout", "catalog", "orders", "payments", "tickets", "ledger", "tenancy", "identity", "audit", "platform"},
	"checkout": {"catalog", "orders", "payments", "tickets", "ledger", "tenancy", "identity", "audit", "platform"},
	"catalog":  {"tenancy", "identity", "audit", "platform"},
	"tickets":  {"tenancy", "identity", "audit", "platform"},
	"ledger":   {"tenancy", "identity", "audit", "platform"},
	"orders":   {"platform"},
	"payments": {"platform"},
	"tenancy":  {"identity", "audit", "platform"},
	"identity": {"audit", "platform"},
	"audit":    {"platform"},
	"platform": {"platform"},
}

func TestModulesImportOnlyWhatTheyMay(t *testing.T) {
	const prefix = "kasa/api/internal/"
	seen := map[string]bool{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		module := strings.Split(filepath.ToSlash(path), "/")[0]
		seen[module] = true
		may, known := allowed[module]
		if !known {
			t.Errorf("%s: module %q is not in the table of layers: add it there", path, module)
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			target, internal := strings.CutPrefix(strings.Trim(spec.Path.Value, `"`), prefix)
			if !internal {
				continue
			}
			target = strings.Split(target, "/")[0]
			ok := false
			for _, name := range may {
				ok = ok || name == target
			}
			if !ok {
				t.Errorf("%s imports %s: %s may import only %v", path, target, module, may)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for module := range allowed {
		if !seen[module] {
			t.Errorf("module %q is in the table but not in the code", module)
		}
	}
}
