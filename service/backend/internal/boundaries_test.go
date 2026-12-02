package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/migrationrules"
)

const module = "github.com/KriszW/cvenhanced/service/backend/"

// allowed says which packages of this service a file may import, by where the file sits (paths
// relative to service/backend, slash-separated). The inlined base (internal/infra) and external
// libraries are always allowed from application code, while internal/infra stays self-contained.
func allowed(file, imported string) bool {
	parts := strings.Split(file, "/")
	switch {
	case strings.HasPrefix(file, "internal/modules/") && len(parts) > 3:
		// A module: its own packages, the platform, and the inlined base; never another module,
		// the system endpoints or the composition root.
		own := "internal/modules/" + parts[2] + "/"
		return strings.HasPrefix(imported+"/", own) ||
			strings.HasPrefix(imported, "internal/platform/") ||
			strings.HasPrefix(imported, "internal/infra/")
	case strings.HasPrefix(file, "internal/platform/"):
		return strings.HasPrefix(imported, "internal/platform/") || strings.HasPrefix(imported, "internal/infra/")
	case strings.HasPrefix(file, "internal/system/"):
		return strings.HasPrefix(imported, "internal/platform/") ||
			strings.HasPrefix(imported, "internal/system/") ||
			strings.HasPrefix(imported, "internal/infra/")
	case strings.HasPrefix(file, "internal/infra/"):
		return strings.HasPrefix(imported, "internal/infra/")
	case strings.HasPrefix(file, "internal/app/"):
		// The composition root, the only place that imports modules.
		return true
	case file == "internal/boundaries_test.go":
		return strings.HasPrefix(imported, "internal/infra/")
	case strings.HasPrefix(file, "cmd/"):
		return !strings.HasPrefix(imported, "internal/modules/")
	}
	return false
}

// Modules import only their own packages, internal/platform/..., the shared base and libraries;
// only the composition root (internal/app) imports modules. Test files are held to the same rules.
func TestModuleBoundaries(t *testing.T) {
	fset := token.NewFileSet()
	checked := 0
	for root, prefix := range map[string]string{".": "internal", filepath.Join("..", "cmd"): "cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = prefix + "/" + filepath.ToSlash(rel)
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			checked++
			for _, spec := range f.Imports {
				imported, _ := strconv.Unquote(spec.Path.Value)
				if !strings.HasPrefix(imported, module) {
					continue
				}
				if local := strings.TrimPrefix(imported, module); !allowed(rel, local) {
					t.Errorf("%s imports %s: modules import only their own packages and internal/platform; only internal/app imports modules", rel, local)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked < 20 {
		t.Fatalf("checked only %d files", checked)
	}
}

func TestTheBoundaryRules(t *testing.T) {
	tests := []struct {
		file, imported string
		want           bool
	}{
		{"internal/modules/jobs/module.go", "internal/modules/jobs/migrations", true},
		{"internal/modules/jobs/commands/x/x.go", "internal/platform/apierrors", true},
		{"internal/modules/jobs/module.go", "internal/modules/identity/domain", false},
		{"internal/modules/jobs/module.go", "internal/modules/jobsextra", false},
		{"internal/modules/jobs/module.go", "internal/app", false},
		{"internal/modules/jobs/module.go", "internal/system", false},
		{"internal/platform/apispec/spec.go", "internal/platform/apierrors", true},
		{"internal/platform/apispec/spec.go", "internal/platform/config", true},
		{"internal/platform/apispec/spec.go", "internal/infra/httpx", true},
		{"internal/platform/apispec/spec.go", "internal/modules/identity", false},
		{"internal/system/system.go", "internal/modules/identity", false},
		{"internal/system/system.go", "internal/infra/hosting", true},
		{"internal/infra/hosting/routers.go", "internal/infra/telemetry", true},
		{"internal/infra/hosting/routers.go", "internal/platform/config", false},
		{"internal/infra/hosting/routers.go", "internal/modules/identity", false},
		{"internal/infra/hosting/routers.go", "internal/app", false},
		{"internal/app/app.go", "internal/modules/identity", true},
		{"cmd/server/main.go", "internal/modules/identity", false},
		{"cmd/server/main.go", "internal/infra/telemetry", true},
		{"cmd/server/main.go", "internal/app", true},
	}
	for _, tt := range tests {
		if got := allowed(tt.file, tt.imported); got != tt.want {
			t.Errorf("allowed(%s, %s) = %v", tt.file, tt.imported, got)
		}
	}
}

// Every migration is expand-only, or marked `-- cvenhanced:contract <reason>` (general rules §6).
func TestMigrationsFollowTheExpandContractRules(t *testing.T) {
	migrationrules.Check(t, ".", nil)
}
