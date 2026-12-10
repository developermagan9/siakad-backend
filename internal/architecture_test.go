package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const modulePrefix = "github.com/example/siakad-backend/"

// TestModuleBoundariesAreRespected mirrors ModularityTests.java:
// enforces strict separation across storage, service, router, application, and pkg layers.
func TestModuleBoundariesAreRespected(t *testing.T) {
	fset := token.NewFileSet()

	checkDir := func(root string, check func(pkgRel string, imports []string)) {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", path, parseErr)
			}
			relDir := filepath.ToSlash(filepath.Dir(path))
			var imps []string
			for _, imp := range file.Imports {
				imps = append(imps, strings.Trim(imp.Path.Value, `"`))
			}
			check(relDir, imps)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}

	checkDir(".", func(pkgRel string, imports []string) {
		for _, imp := range imports {
			if !strings.HasPrefix(imp, modulePrefix) {
				continue
			}
			target := strings.TrimPrefix(imp, modulePrefix)

			switch {
			case strings.HasPrefix(pkgRel, "pkg"):
				if strings.HasPrefix(target, "internal/") {
					t.Errorf("pkg package %s must not import internal package %s", pkgRel, target)
				}
			case strings.HasPrefix(pkgRel, "internal/storage"):
				if strings.HasPrefix(target, "internal/service/") ||
					strings.HasPrefix(target, "internal/router/") ||
					strings.HasPrefix(target, "internal/application") {
					t.Errorf("storage package %s must not import %s", pkgRel, target)
				}
			case strings.HasPrefix(pkgRel, "internal/service/"):
				modName := strings.TrimPrefix(pkgRel, "internal/service/")
				if idx := strings.IndexByte(modName, '/'); idx >= 0 {
					modName = modName[:idx]
				}
				if strings.HasPrefix(target, "internal/storage/") {
					storageMod := strings.TrimPrefix(target, "internal/storage/")
					if idx := strings.IndexByte(storageMod, '/'); idx >= 0 {
						storageMod = storageMod[:idx]
					}
					if storageMod != modName {
						t.Errorf("service/%s must not bypass module boundary to import storage/%s", modName, storageMod)
					}
				}
				if strings.HasPrefix(target, "internal/router/") || strings.HasPrefix(target, "internal/application") {
					t.Errorf("service/%s must not import %s", modName, target)
				}
			case strings.HasPrefix(pkgRel, "internal/router/"):
				if strings.HasPrefix(target, "internal/storage/") {
					t.Errorf("router package %s must not import storage directly (%s)", pkgRel, target)
				}
			}
		}
	})
}
