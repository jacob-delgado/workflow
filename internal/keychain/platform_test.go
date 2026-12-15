// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package keychain_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"

	"github.com/jacob-delgado/workflow/internal/keychain"
)

// usrBinSecurity is the one security workflow runs: macOS's own, whatever
// PATH holds.
const usrBinSecurity = "/usr/bin/security"

// A security earlier on PATH would be handed every secret on its input, so
// the item names macOS's own by its path, and a runner never looks one up.
func TestItemRunsSecurityFromUsrBin(t *testing.T) {
	t.Parallel()

	// Arrange
	var runs []ran

	item := itemFor(t, recordingRunner(&runs, nil))

	// Act
	err := errors.Join(item.Store(t.Context(), "s3cret"), item.Delete(t.Context()))
	_, readErr := item.Read(t.Context())

	// Assert
	if err != nil || !errors.Is(readErr, keychain.ErrNotStored) || len(runs) != 4 {
		t.Fatalf("store, delete and read = %v, %v after %d runs; want each run, the item gone", err, readErr, len(runs))
	}

	for _, run := range runs {
		if run.program.Path != usrBinSecurity || run.program.Name != securityProgram {
			t.Errorf("ran %q at %q, want %s by its path", run.program.Name, run.program.Path, usrBinSecurity)
		}
	}
}

func TestTheZeroPlatformReachesNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	finding, err := keychain.Remembered(keychain.Platform{}).Find(t.Context())

	// Act
	_, itemErr := finding.Item(keychain.Slack)

	// Assert
	if err != nil || !errors.Is(itemErr, keychain.ErrNoKeychain) {
		t.Errorf("the zero platform's item = %v (finding: %v); want %v", itemErr, err, keychain.ErrNoKeychain)
	}
}

// A test that names macOS and forgets its runner reaches no keychain, never
// the one of the machine it runs on.
func TestAPlatformWithNoRunnerReachesNoKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	store := storeOn(t, onMacOS(nil, loggedInAs(loginName), ""))

	// Act
	err := store(t.Context(), keychain.Slack, "s3cret")

	// Assert
	if !errors.Is(err, keychain.ErrNoRunner) {
		t.Errorf("store = %v, want %v", err, keychain.ErrNoRunner)
	}
}

func TestSystemIsThisMachine(t *testing.T) {
	t.Parallel()

	// Arrange
	missing := filepath.Join(t.TempDir(), "missing")

	// Act
	system := keychain.System()

	// Assert
	if system.GOOS != runtime.GOOS || system.Run == nil || system.CurrentUser == nil || system.Getenv == nil {
		t.Errorf("System() = %+v, want this machine's system with a runner, a user lookup and its variables", system)
	}

	if !system.Exists(t.TempDir()) || system.Exists(missing) {
		t.Errorf("System().Exists finds a directory there %t and one missing %t, want only the first",
			system.Exists(t.TempDir()), system.Exists(missing))
	}
}

// mainFile is the one file of the command that may ask for the machine's own
// keychain; realKeychainHelper and realKeychainTest the two of the tests that
// may, each skipping unless WORKFLOW_REAL_KEYCHAIN is 1, which only CI's
// keychain jobs set; and systemTest the test of System itself, which reads it
// and reaches nothing.
const (
	mainFile           = "cmd/workflow/main.go"
	realKeychainHelper = "internal/cli/clitest/realkeychain.go"
	realKeychainTest   = "internal/keychain/real_test.go"
	systemTest         = "internal/keychain/platform_test.go"
)

// The import paths of this package, and of the package whose Capture runs a
// program for real.
const (
	keychainPath = "github.com/jacob-delgado/workflow/internal/keychain"
	procPath     = "github.com/jacob-delgado/workflow/internal/proc"
)

// A test that reached keychain.System would run the machine's own security
// against the developer's keychain, so only the command's main may name it,
// and the two files of the tests that opt in to a real keychain, which skip
// unless asked: called or handed on as a value, inside this package as
// outside it. A Platform built by hand with proc.Capture as its runner
// reaches the same keychain, so only System may build one.
func TestOnlyMainReachesTheSystemKeychain(t *testing.T) {
	t.Parallel()

	// Arrange
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("finding the module's root: %v", err)
	}

	// Act
	reaching, err := filesReachingTheSystem(root)
	// Assert
	if err != nil {
		t.Fatalf("reading the module's Go files: %v", err)
	}

	if want := []string{mainFile, realKeychainHelper, realKeychainTest}; !slices.Equal(reaching, want) {
		t.Errorf("the system's keychain is reached in %q, want %q alone", reaching, want)
	}
}

// filesReachingTheSystem is each Go file under root, relative to it, but
// systemTest, that reaches the machine's own keychain, as reaches tells.
func filesReachingTheSystem(root string) ([]string, error) {
	var reaching []string

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			return skipped(root, path, entry)
		}

		relative, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("naming %s from the module's root: %w", path, err)
		}

		if filepath.Ext(path) != ".go" || filepath.ToSlash(relative) == systemTest {
			return nil
		}

		reached, err := fileReaches(path)
		if reached {
			reaching = append(reaching, filepath.ToSlash(relative))
		}

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("walking %s: %w", root, err)
	}

	return reaching, nil
}

// skipped is filepath.SkipDir for a directory under root that holds no Go
// file of the module's own build: hidden, the web's dependencies, scratch,
// or a test's data.
func skipped(root, path string, entry fs.DirEntry) error {
	base := entry.Name()
	if path != root && (base[0] == '.' || slices.Contains([]string{"node_modules", "tmp", "testdata"}, base)) {
		return filepath.SkipDir
	}

	return nil
}

// fileReaches reports whether the Go file at path reaches the machine's own
// keychain.
func fileReaches(path string) (bool, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return false, fmt.Errorf("parsing %s: %w", path, err)
	}

	local := importedAs(file, keychainPath)
	if file.Name.Name == "keychain" {
		local = ""
	}

	return reaches(file, local, importedAs(file, procPath)), nil
}

// reaches reports whether file reaches the machine's own keychain: by naming
// System anywhere but in its own declaration, or by building a Platform that
// names proc.Capture. local is this package's name in file, "" inside it, and
// capture's the proc package's, each "-" where file does not import it.
func reaches(file *ast.File, local, capture string) bool {
	found := false

	ast.Inspect(file, func(node ast.Node) bool {
		if declaresSystem(node, local) {
			return false
		}

		found = found || namesSystem(node, local) || buildsTheSystem(node, local, capture)

		return !found
	})

	return found
}

// declaresSystem reports whether node is System's own declaration, inside
// this package: the one place it is named and Platform is built with
// proc.Capture without reaching anything.
func declaresSystem(node ast.Node, local string) bool {
	declaration, ok := node.(*ast.FuncDecl)

	return ok && local == "" && declaration.Recv == nil && declaration.Name.Name == "System"
}

// namesSystem reports whether node names System: as local.System, or bare
// inside this package, called or not.
func namesSystem(node ast.Node, local string) bool {
	switch expression := node.(type) {
	case *ast.SelectorExpr:
		return qualifiedAs(expression, local, "System")
	case *ast.Ident:
		return local == "" && expression.Name == "System"
	default:
		return false
	}
}

// buildsTheSystem reports whether node is a Platform literal that names
// proc.Capture, under capture, anywhere in it.
func buildsTheSystem(node ast.Node, local, capture string) bool {
	literal, ok := node.(*ast.CompositeLit)
	if !ok || !namesPlatform(literal.Type, local) {
		return false
	}

	found := false

	ast.Inspect(literal, func(inner ast.Node) bool {
		selector, isSelector := inner.(*ast.SelectorExpr)
		found = found || isSelector && qualifiedAs(selector, capture, "Capture")

		return !found
	})

	return found
}

// namesPlatform reports whether a literal's type names this package's
// Platform: local.Platform, or bare inside this package.
func namesPlatform(literalType ast.Expr, local string) bool {
	switch named := literalType.(type) {
	case *ast.SelectorExpr:
		return qualifiedAs(named, local, "Platform")
	case *ast.Ident:
		return local == "" && named.Name == "Platform"
	default:
		return false
	}
}

// qualifiedAs reports whether selector is qualifier.name.
func qualifiedAs(selector *ast.SelectorExpr, qualifier, name string) bool {
	identifier, ok := selector.X.(*ast.Ident)

	return ok && identifier.Name == qualifier && selector.Sel.Name == name
}

// importedAs is the name file imports the package at importPath under, or
// "-" where it does not import it.
func importedAs(file *ast.File, importPath string) string {
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil || imported != importPath {
			continue
		}

		if spec.Name != nil {
			return spec.Name.Name
		}

		return path.Base(importPath)
	}

	return "-"
}
