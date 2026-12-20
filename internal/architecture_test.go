package internal_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const module = "github.com/Infinite-Locus-Product/wiab-be/internal/"

// rules lists, per layer, the only internal packages it may import. The hexagonal dependency direction is
// adapters -> app -> domain: nothing in the core may know about HTTP, GORM or any vendor.
var rules = map[string][]string{
	"domain":                     {},
	"app/port":                   {"domain"},
	"app":                        {"domain", "app/port"},
	"adapter/postgres":           {"domain", "app/port"},
	"adapter/sms":                {"domain", "app/port"},
	"adapter/captcha":            {"domain", "app/port"},
	"adapter/ratelimit":          {"domain", "app/port"},
	"adapter/security":           {"domain", "app/port"},
	"adapter/partner":            {"domain", "app/port"},
	"adapter/partner/jiab":       {"domain", "app/port", "adapter/partner"},
	"adapter/httpapi":            {"domain", "app", "app/port", "adapter/httpapi/dto", "adapter/httpapi/middleware"},
	"adapter/httpapi/middleware": {"domain", "app/port", "adapter/httpapi/dto"},
	"platform/config":            {},
	"platform/database":          {"platform/config"},
	"platform/logx":              {},
}

var thirdPartyBannedInCore = []string{"gorm.io", "github.com/gin-gonic", "github.com/jackc", "github.com/golang-jwt", "net/http"}

func TestDependenciesPointInwards(t *testing.T) {
	for layer, allowed := range rules {
		imports := importsOf(t, layer)
		for pkgImport := range imports {
			if !strings.HasPrefix(pkgImport, module) {
				continue
			}
			rel := strings.TrimPrefix(pkgImport, module)
			assert.Truef(t, contains(allowed, rel), "layer %q must not import %q", layer, rel)
		}
	}
}

func TestCoreHasNoFrameworkImports(t *testing.T) {
	for _, layer := range []string{"domain", "app", "app/port"} {
		for pkgImport := range importsOf(t, layer) {
			for _, banned := range thirdPartyBannedInCore {
				assert.Falsef(t, strings.HasPrefix(pkgImport, banned), "%q (core) imports %q", layer, pkgImport)
			}
		}
	}
}

func importsOf(t *testing.T, layer string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	dir := filepath.FromSlash(layer)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, e.Name()), nil, parser.ImportsOnly)
		require.NoError(t, err)
		for _, imp := range f.Imports {
			out[strings.Trim(imp.Path.Value, `"`)] = true
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
