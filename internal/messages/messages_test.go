package messages

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/penguin04172/rallypilot-fms/web"
)

// codeArgument says which argument of each message call is the code. arena's
// blocked helper takes a code too.
var codeArgument = map[string]int{"New": 0, "Wrap": 1, "WrapCause": 2, "blocked": 0}

// Every code the back end uses must be in the catalog, or the console would get a
// bare code instead of a sentence.
func TestEveryUsedCodeIsInTheCatalog(t *testing.T) {
	root := filepath.Join("..", "..")
	used := map[string]string{}
	for _, directory := range []string{"internal", "tools"} {
		err := filepath.WalkDir(filepath.Join(root, directory), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			for code, position := range codesIn(t, path) {
				used[code] = position
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(used) == 0 {
		t.Fatal("found no message codes")
	}
	for code, position := range used {
		if !Known(code) {
			t.Errorf("%s uses %q, which is not in web/src/messages.json", position, code)
		}
	}
}

func codesIn(t *testing.T, path string) map[string]string {
	t.Helper()
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := ""
		switch function := call.Fun.(type) {
		case *ast.SelectorExpr:
			if pkg, ok := function.X.(*ast.Ident); ok && pkg.Name == "messages" {
				name = function.Sel.Name
			}
		case *ast.Ident:
			if function.Name == "blocked" {
				name = function.Name
			}
		}
		index, ok := codeArgument[name]
		if !ok || index >= len(call.Args) {
			return true
		}
		// A helper that only passes its own code parameter on, as blocked does, is fine.
		if forwarded, ok := call.Args[index].(*ast.Ident); ok && forwarded.Name == "code" {
			return true
		}
		literal, ok := call.Args[index].(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			t.Errorf("%s: a message code must be written out", files.Position(call.Pos()))
			return true
		}
		code, err := strconv.Unquote(literal.Value)
		if err != nil {
			t.Fatal(err)
		}
		codes[code] = files.Position(call.Pos()).String()
		return true
	})
	return codes
}

var placeholder = regexp.MustCompile(`\{[a-z]+\}`)

// Each translation must take the same values as the English, or a value would go
// missing on screen.
func TestTranslationsHaveTheSamePlaceholders(t *testing.T) {
	var entries map[string]map[string]string
	if err := json.Unmarshal(web.Messages, &entries); err != nil {
		t.Fatal(err)
	}
	for code, entry := range entries {
		if entry["en"] == "" || entry["zh"] == "" {
			t.Errorf("%s lacks a sentence: %v", code, entry)
			continue
		}
		english := placeholder.FindAllString(entry["en"], -1)
		chinese := placeholder.FindAllString(entry["zh"], -1)
		slices.Sort(english)
		slices.Sort(chinese)
		if !slices.Equal(english, chinese) {
			t.Errorf("%s: English has %v, Chinese has %v", code, english, chinese)
		}
	}
}

func TestMessagesRenderAndWrap(t *testing.T) {
	kind := errors.New("conflict")
	cause := Wrap(nil, "team.not_in_event", "team", 254)
	err := WrapCause(kind, cause, "team.wpa_key_invalid", "team", 1678)
	if !errors.Is(err, kind) || !errors.Is(err, cause) {
		t.Fatal("kind or cause lost")
	}
	if got, want := Describe(err), "Team 1678: Team 254 is not in this event"; got != want {
		t.Fatalf("Describe = %q, want %q", got, want)
	}
	if got := err.Error(); !strings.HasPrefix(got, "conflict: ") {
		t.Fatalf("Error = %q", got)
	}
}

// The catalog file the console imports must be the one compiled into the back end.
func TestCatalogIsTheConsoleFile(t *testing.T) {
	onDisk, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "messages.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != string(web.Messages) {
		t.Fatal("embedded catalog differs from web/src/messages.json")
	}
}
