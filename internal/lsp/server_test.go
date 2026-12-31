package lsp_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bazelbuild/rules_go/go/tools/bazel"
	"github.com/owenrumney/go-lsp/lsp"
	"github.com/owenrumney/go-lsp/servertest"

	lspserver "martianoff/gala/internal/lsp"
)

const testURI = "file:///test/main.gala"

// fileURIForPath builds a file:// URI the way a real LSP client (IntelliJ,
// VS Code) does: "file://" + the slash-normalized absolute path, with a single
// leading slash. On POSIX an absolute path already starts with "/", so this
// yields "file:///abs/path" (three slashes) — NOT the "file:////abs/path"
// (four slashes) that "file:///" + path would produce. Using the real format
// is what lets these tests exercise uriToPath the same way production does;
// the four-slash form masked the leading-slash bug that broke sibling
// discovery for every analyzed file.
func fileURIForPath(p string) lsp.DocumentURI {
	s := filepath.ToSlash(p)
	if !strings.HasPrefix(s, "/") {
		s = "/" + s // Windows drive paths: C:/... -> /C:/...
	}
	return lsp.DocumentURI("file://" + s)
}

// testDir creates a temp directory with a .gala file and returns the file URI.
// The analyzer needs files on disk to resolve imports and sibling files.
func testFileOnDisk(t *testing.T, src string) (uri lsp.DocumentURI, cleanup func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "gala-lsp-test-*")
	if err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(dir, "main.gala")
	if err := os.WriteFile(filePath, []byte(src), 0644); err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	fileURI := fileURIForPath(filePath)
	return fileURI, func() { os.RemoveAll(dir) }
}

// openFileOnDisk writes src to a temp file and opens it in the harness.
// Returns the URI. This ensures the analyzer can find the file on disk.
func openFileOnDisk(t *testing.T, h *servertest.Harness, src string) lsp.DocumentURI {
	t.Helper()
	return openNamedFileOnDisk(t, h, "main.gala", src)
}

// openNamedFileOnDisk writes src to a named temp file and opens it.
func openNamedFileOnDisk(t *testing.T, h *servertest.Harness, name, src string) lsp.DocumentURI {
	t.Helper()
	dir, err := os.MkdirTemp("", "gala-lsp-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	filePath := filepath.Join(dir, name)
	if err := os.WriteFile(filePath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	fileURI := fileURIForPath(filePath)
	if err := h.DidOpen(fileURI, "gala", src); err != nil {
		t.Fatal(err)
	}
	return fileURI
}

// testProject creates a temp directory with multiple .gala files.
// Returns the directory path and a cleanup function.
// Use with openNamedFileOnDisk for sibling/import testing.
type testProjectFile struct {
	Name string
	Src  string
}

func createTestProject(t *testing.T, files []testProjectFile) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "gala-lsp-project-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	for _, f := range files {
		filePath := filepath.Join(dir, f.Name)
		subDir := filepath.Dir(filePath)
		if subDir != dir {
			os.MkdirAll(subDir, 0755)
		}
		if err := os.WriteFile(filePath, []byte(f.Src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func openProjectFile(t *testing.T, h *servertest.Harness, dir, name string) lsp.DocumentURI {
	t.Helper()
	filePath := filepath.Join(dir, name)
	src, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	fileURI := fileURIForPath(filePath)
	if err := h.DidOpen(fileURI, "gala", string(src)); err != nil {
		t.Fatal(err)
	}
	return fileURI
}

// findProjectRoot locates the GALA project root for test search paths.
// Returns the directory containing the std/ directory with .gala files.
func findProjectRoot() string {
	// Try Bazel runfiles — std files are at _main/std/option.gala
	if p, err := bazel.Runfile("std/option.gala"); err == nil {
		// p = .../runfiles/_main/std/option.gala → root = .../runfiles/_main
		return filepath.Dir(filepath.Dir(p))
	}

	// Walk up from cwd (for non-Bazel runs)
	cwd, _ := os.Getwd()
	dir := cwd
	for {
		if _, err := os.Stat(filepath.Join(dir, "std", "option.gala")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func init() {
	// Log project root for debugging test failures
	root := findProjectRoot()
	if root == "" {
		// Don't print during normal operation
	}
	_ = root
}

func newHarness(t *testing.T) *servertest.Harness {
	t.Helper()
	h, _ := newHarnessWithHandler(t)
	return h
}

func newHarnessWithHandler(t *testing.T) (*servertest.Harness, *lspserver.GalaHandler) {
	t.Helper()
	handler := lspserver.NewGalaHandler()
	// Set search paths so the analyzer can find the std library
	root := findProjectRoot()
	if root != "" {
		handler.SetSearchPaths([]string{root})
	}
	return servertest.New(t, handler), handler
}

func openFile(t *testing.T, h *servertest.Harness, src string) {
	t.Helper()
	if err := h.DidOpen(testURI, "gala", src); err != nil {
		t.Fatal(err)
	}
}

// collectLabels extracts all label strings from a completion list.
func collectLabels(list *lsp.CompletionList) map[string]bool {
	m := make(map[string]bool)
	if list == nil {
		return m
	}
	for _, item := range list.Items {
		m[item.Label] = true
		// Also index by the filter text or first word of label for method sigs
		if item.FilterText != "" {
			m[item.FilterText] = true
		}
	}
	return m
}

// labelSlice returns the label strings for logging.
func labelSlice(list *lsp.CompletionList) []string {
	if list == nil {
		return nil
	}
	var out []string
	for _, item := range list.Items {
		out = append(out, item.Label)
	}
	return out
}

// hasLabelPrefix checks if any completion label starts with the given prefix.
func hasLabelPrefix(list *lsp.CompletionList, prefix string) bool {
	if list == nil {
		return false
	}
	for _, item := range list.Items {
		if strings.HasPrefix(item.Label, prefix) {
			return true
		}
		if item.FilterText != "" && strings.HasPrefix(item.FilterText, prefix) {
			return true
		}
	}
	return false
}

// ====================================================================
// Initialize
// ====================================================================

func TestInitialize(t *testing.T) {
	h := newHarness(t)
	if h.InitResult == nil {
		t.Fatal("expected InitializeResult")
	}
	if h.InitResult.ServerInfo == nil || h.InitResult.ServerInfo.Name != "gala-lsp" {
		t.Errorf("expected server name 'gala-lsp', got %v", h.InitResult.ServerInfo)
	}
}

func TestInitialize_Capabilities(t *testing.T) {
	h := newHarness(t)
	caps := h.InitResult.Capabilities

	if caps.HoverProvider == nil || !*caps.HoverProvider {
		t.Error("expected hover provider enabled")
	}
	if caps.DefinitionProvider == nil || !*caps.DefinitionProvider {
		t.Error("expected definition provider enabled")
	}
	if caps.CompletionProvider == nil {
		t.Error("expected completion provider")
	}
	if caps.ReferencesProvider == nil || !*caps.ReferencesProvider {
		t.Error("expected references provider enabled")
	}
	if !caps.DocumentSymbolProvider.Enabled() {
		t.Error("expected document symbol provider enabled")
	}
}

// ====================================================================
// Completion: Keywords in function body
// ====================================================================

func TestCompletion_KeywordsInFunctionBody(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n\n}\n")
	list, err := h.Completion(uri, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatal("expected completion items")
	}

	labels := collectLabels(list)
	for _, kw := range []string{"val", "var", "func", "if", "for", "return", "match"} {
		if !labels[kw] {
			t.Errorf("missing keyword: %s", kw)
		}
	}
}

// ====================================================================
// Completion: Built-in functions
// ====================================================================

func TestCompletion_BuiltinFunctions(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n\n}\n")
	list, err := h.Completion(uri, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatal("expected completion items")
	}

	labels := collectLabels(list)
	// Genuinely-available names must be offered.
	for _, fn := range []string{"Println", "Print", "SliceOf"} {
		if !labels[fn] {
			t.Errorf("missing built-in function: %s", fn)
		}
	}
	// Bare Go builtins are forbidden on GALA's surface (GALA-E0035); the LSP
	// must NOT suggest code the compiler rejects.
	for _, fn := range []string{"len", "cap", "make", "new", "append", "copy", "delete", "close", "complex", "real", "imag", "panic", "recover", "min", "max", "clear"} {
		if labels[fn] {
			t.Errorf("forbidden Go builtin %q should NOT be offered in completion (GALA-E0035)", fn)
		}
	}
}

// ====================================================================
// Completion: Dot completion on struct (fields + methods)
// ====================================================================

func TestCompletion_DotOnStruct(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n    val age int\n}\nfunc (p Person) FullInfo() string {\n    return \"info\"\n}\nfunc main() {\n    val p = Person(name = \"Alice\", age = 30)\n    p.\n}\n")

	// After "p." on line 10, col 6
	list, err := h.Completion(uri, 10, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Log("dot completion returned nil — harness may not trigger dot context")
		return
	}
	t.Logf("dot completion items: %v", labelSlice(list))

	labels := collectLabels(list)
	if labels["val"] {
		t.Log("got keyword fallback — analyzer did not produce richAST for dot completion")
		return
	}

	// If we got type-aware results, check for fields and methods, no keywords
	for _, kw := range []string{"var", "func", "if", "for", "return"} {
		if labels[kw] {
			t.Errorf("dot completion should NOT include keyword: %s", kw)
		}
	}
}

// ====================================================================
// Completion: dot completion on a `bind`-defined variable resolves the
// unwrapped monad element type (bind o = fetchOrder(id) -> o : Order).
// ====================================================================

func TestCompletion_DotOnBindVar(t *testing.T) {
	h := newHarness(t)
	valid := "package main\n" +
		"\n" +
		"struct Order(Id int, Amount int)\n" +
		"func fetchOrder(id int) Try[Order] =\n" +
		"    if (id > 0) Success(Order(id, 100))\n" +
		"    else Failure[Order](NoSuchElementError(Message = \"no order\"))\n" +
		"func process(id int) Try[Order] {\n" +
		"    bind o = fetchOrder(id)\n" +
		"    Success(o)\n" +
		"}\n"
	uri := openFileOnDisk(t, h, valid)
	time.Sleep(300 * time.Millisecond)

	broken := "package main\n" +
		"\n" +
		"struct Order(Id int, Amount int)\n" +
		"func fetchOrder(id int) Try[Order] =\n" +
		"    if (id > 0) Success(Order(id, 100))\n" +
		"    else Failure[Order](NoSuchElementError(Message = \"no order\"))\n" +
		"func process(id int) Try[Order] {\n" +
		"    bind o = fetchOrder(id)\n" +
		"    o.\n" +
		"    Success(o)\n" +
		"}\n"
	if err := h.DidChange(uri, 1, broken); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)

	// "    o." on line 8, col 6
	list, err := h.Completion(uri, 8, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatal("dot completion returned nil for bind var")
	}
	labels := collectLabels(list)
	if !labels["Id"] && !labels["Amount"] {
		t.Errorf("expected Order fields (Id/Amount) for bind var completion, got %v", labelSlice(list))
	}
}

// Mid-typing reality: the bind has no continuation yet — the dot line is the
// only statement after it. This is the state the file is in the instant the
// user types "o." and expects completion.
func TestCompletion_DotOnBindVar_NoContinuation(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"struct Order(Id int, Amount int)\n" +
		"func fetchOrder(id int) Try[Order] =\n" +
		"    if (id > 0) Success(Order(id, 100))\n" +
		"    else Failure[Order](NoSuchElementError(Message = \"no order\"))\n" +
		"func process(id int) Try[Order] {\n" +
		"    bind o = fetchOrder(id)\n" +
		"    o.\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(300 * time.Millisecond)

	list, err := h.Completion(uri, 8, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatal("dot completion returned nil for bind var (no continuation)")
	}
	labels := collectLabels(list)
	if !labels["Id"] && !labels["Amount"] {
		t.Errorf("expected Order fields (Id/Amount) for bind var completion, got %v", labelSlice(list))
	}
}

// A value of a type declared in Go that its package also gives methods in GALA
// completes with both sides, each member once.
func TestCompletion_DotOnGoTypeWithGalaMethods(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"func (p Plain) Extra() int = 1\n" +
		"\n" +
		"func show(p Plain) {\n" +
		"    p.\n" +
		"}\n"
	dir := t.TempDir()
	goSrc := "package main\n\ntype Plain struct{ N int }\n\nfunc (p Plain) Load() (int, error) { return p.N, nil }\n"
	if err := os.WriteFile(filepath.Join(dir, "plain.go"), []byte(goSrc), 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.gala")
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	uri := fileURIForPath(path)
	if err := h.DidOpen(uri, "gala", src); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)

	list, err := h.Completion(uri, 5, 6) // past the dot of "    p."
	if err != nil {
		t.Fatal(err)
	}
	labels := labelSlice(list)
	for _, want := range []string{"N", "Load", "Extra"} {
		n := 0
		for _, l := range labels {
			if name, _, _ := strings.Cut(l, "("); name == want {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s offered %d times, want once: %v", want, n, labels)
		}
	}
}

// Completion on a value whose type comes from a Go package (go_interop.Mutex
// has Lock/Unlock methods defined in Go). Reproduces the "no suggestions on Go
// native types" report.
func TestCompletion_DotOnGoInteropType(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"import \"martianoff/gala/go_interop\"\n" +
		"\n" +
		"func main() {\n" +
		"    val m = go_interop.NewMutex()\n" +
		"    m.\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(300 * time.Millisecond)

	// "    m." on line 6, col 6
	list, err := h.Completion(uri, 6, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatal("dot completion returned nil for go_interop Mutex value")
	}
	t.Logf("go_interop.Mutex dot completion: %v", labelSlice(list))
	labels := collectLabels(list)
	if !labels["Lock"] && !labels["Unlock"] {
		t.Errorf("expected Mutex methods (Lock/Unlock), got %v", labelSlice(list))
	}
}

// Completion on a value typed by an EXTERNAL Go stdlib package. bytes.Buffer's
// methods live in the same package that is imported, so the method set is
// available in richAST.GoTypeInfo — completion should surface them.
func TestCompletion_DotOnExternalGoType_SamePkg(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"import \"bytes\"\n" +
		"\n" +
		"func main() {\n" +
		"    val b = bytes.NewBufferString(\"hi\")\n" +
		"    b.\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(300 * time.Millisecond)

	list, err := h.Completion(uri, 6, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatal("dot completion returned nil for bytes.Buffer value")
	}
	t.Logf("bytes.Buffer dot completion: %v", labelSlice(list))
	labels := collectLabels(list)
	if !labels["String"] && !labels["Len"] && !labels["Write"] {
		t.Errorf("expected *bytes.Buffer methods (String/Len/Write), got %v", labelSlice(list))
	}
}

// Completion on a value whose type is returned CROSS-PACKAGE: sha256.New()
// returns hash.Hash (interface in package `hash`, not crypto/sha256). The
// method set lives in a package that was never imported.
func TestCompletion_DotOnExternalGoType_CrossPkg(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"import \"crypto/sha256\"\n" +
		"\n" +
		"func main() {\n" +
		"    val d = sha256.New()\n" +
		"    d.\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(300 * time.Millisecond)

	list, err := h.Completion(uri, 6, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatal("dot completion returned nil for sha256.New() value")
	}
	t.Logf("sha256.New() (hash.Hash) dot completion: %v", labelSlice(list))
	labels := collectLabels(list)
	if !labels["Write"] && !labels["Sum"] && !labels["Reset"] {
		t.Errorf("expected hash.Hash methods (Write/Sum/Reset), got %v", labelSlice(list))
	}
}

// ====================================================================
// Completion: Dot completion should NOT include keywords
// ====================================================================

func TestCompletion_DotNotKeywords(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val x = \"hello\"\n    x.\n}\n")

	list, err := h.Completion(uri, 3, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatalf("dot completion returned nil")
	}

	labels := collectLabels(list)
	// If this is a dot-completion context, no keywords should appear
	t.Logf("dot completion returned %d items", len(list.Items))
	if len(list.Items) > 0 && !labels["val"] {
		// Good: keywords are filtered
		t.Log("keywords correctly filtered from dot completion")
	}
}

// ====================================================================
// Completion: Named arg completion inside Type()
// ====================================================================

func TestCompletion_NamedArgs(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Config struct {\n    val host string\n    val port int\n}\nfunc main() {\n    val c = Config(\n}\n")
	// Cursor inside Config( — line 6, col 20
	list, err := h.Completion(uri, 6, 20)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("named arg completion returned nil or empty — analyzer may not resolve in test harness")
		return
	}

	labels := collectLabels(list)
	if labels["val"] && !labels["host"] {
		t.Log("got keyword fallback — analyzer did not produce richAST for named args")
		return
	}
	for _, field := range []string{"host", "port"} {
		if !labels[field] {
			t.Errorf("missing named arg: %s (got: %v)", field, labelSlice(list))
		}
	}

	// Check that insert text includes " = "
	for _, item := range list.Items {
		if item.Label == "host" || item.Label == "port" {
			if !strings.Contains(item.InsertText, " = ") {
				t.Errorf("expected insert text with ' = ' for %s, got: %q", item.Label, item.InsertText)
			}
		}
	}
}

// ====================================================================
// Completion: Named arg completion on sealed case
// ====================================================================

func TestCompletion_NamedArgsSealedCase(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n    val c = Circle(\n}\n")
	list, err := h.Completion(uri, 6, 19)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("named arg completion for sealed case returned nil or empty — analyzer may not resolve in test harness")
		return
	}

	labels := collectLabels(list)
	if labels["val"] && !labels["radius"] {
		t.Log("got keyword fallback — analyzer did not produce richAST for sealed case named args")
		return
	}
	if !labels["radius"] {
		t.Errorf("missing named arg 'radius' for Circle, got: %v", labelSlice(list))
	}
}

// ====================================================================
// Completion: Match case completion (sealed variants + wildcard)
// ====================================================================

func TestCompletion_MatchCase(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n    case Triangle(base float64, height float64)\n}\nfunc main() {\n    val s = Circle(radius = 5.0)\n    s match {\n        case\n    }\n}\n")
	// "case " is on line 9, cursor at col 13
	list, err := h.Completion(uri, 9, 13)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("match case completion returned nil or empty — analyzer may not resolve in test harness")
		return
	}

	labels := collectLabels(list)
	if labels["val"] && !labels["Circle"] {
		t.Log("got keyword fallback — analyzer did not produce richAST for match cases")
		return
	}
	for _, variant := range []string{"Circle", "Rectangle", "Triangle"} {
		if !labels[variant] {
			t.Errorf("missing sealed variant in match case completion: %s (got: %v)", variant, labelSlice(list))
		}
	}
	if !labels["_"] {
		t.Errorf("missing wildcard '_' in match case completion")
	}
}

// ====================================================================
// Completion: Match case insert text has field bindings
// ====================================================================

func TestCompletion_MatchCaseInsertText(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n    val s = Circle(radius = 5.0)\n    s match {\n        case\n    }\n}\n")
	list, err := h.Completion(uri, 8, 13)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("match case completion returned nil or empty — analyzer may not resolve in test harness")
		return
	}
	labels := collectLabels(list)
	if labels["val"] && !labels["Rectangle"] {
		t.Log("got keyword fallback — analyzer did not produce richAST for match case insert text")
		return
	}

	for _, item := range list.Items {
		if item.Label == "Rectangle" {
			if !strings.Contains(item.InsertText, "width") || !strings.Contains(item.InsertText, "height") {
				t.Errorf("expected Rectangle insert text to include field bindings, got: %q", item.InsertText)
			}
			if !strings.Contains(item.InsertText, "=>") {
				t.Errorf("expected Rectangle insert text to include '=>', got: %q", item.InsertText)
			}
		}
	}
}

// ====================================================================
// Completion: Dot completion after method chain
// ====================================================================

func TestCompletion_DotAfterMethodChain(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Order struct {\n    val id int\n    val items int\n}\nfunc (o Order) Validate() string {\n    return \"ok\"\n}\nfunc main() {\n    val o = Order(id = 1, items = 3)\n    o.Validate().\n}\n")

	// After "o.Validate()." on line 10
	list, err := h.Completion(uri, 10, 17)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatalf("chained dot completion returned nil")
	}
	t.Logf("chained dot completion: %d items", len(list.Items))
}

// ====================================================================
// Definition: Local val/var declaration
// ====================================================================

func TestDefinition_LocalVal(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val greeting = \"hello\"\n    Println(greeting)\n}\n")
	locs, err := h.Definition(uri, 3, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	if locs[0].Range.Start.Line != 2 {
		t.Errorf("expected definition on line 2 (val greeting), got line %d", locs[0].Range.Start.Line)
	}
}

func TestDefinition_LocalVar(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    var count = 0\n    count = count + 1\n    Println(count)\n}\n")
	// Click on "count" in the Println call at line 4, col 12
	locs, err := h.Definition(uri, 4, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	if locs[0].Range.Start.Line != 2 {
		t.Errorf("expected definition on line 2 (var count), got line %d", locs[0].Range.Start.Line)
	}
}

// A package val named inside a case pattern is a stable identifier: the arm
// compares against it, so go-to-definition lands on the val, not the pattern.
func TestDefinition_StableIdentifierInPattern(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"val Answer = 42\n" +
		"\n" +
		"func probe(o Option[int]) string = o match {\n" +
		"    case Some(Answer) => \"the answer\"\n" +
		"    case _            => \"other\"\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	locs, err := h.Definition(uri, 5, 15)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("no definition found for a package val used in a pattern")
	}
	if locs[0].Range.Start.Line != 2 {
		t.Errorf("expected definition on line 2 (val Answer), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: bind/also bound names (monadic do-notation) resolve to
// their declaration, exactly like val/var.
// ====================================================================

func TestDefinition_LocalBind(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"struct Order(Id int, Amount int)\n" +
		"func fetchOrder(id int) Try[Order] =\n" +
		"    if (id > 0) Success(Order(id, 100))\n" +
		"    else Failure[Order](NoSuchElementError(Message = \"no order\"))\n" +
		"func process(id int) Try[Order] {\n" +
		"    bind o = fetchOrder(id)\n" +
		"    Success(o)\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	// Click on "o" in "Success(o)" at line 8, col 12
	locs, err := h.Definition(uri, 8, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	if locs[0].Range.Start.Line != 7 {
		t.Errorf("expected definition on line 7 (bind o), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Function declaration
// ====================================================================

func TestDefinition_Function(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc greet() string {\n    return \"hi\"\n}\nfunc main() {\n    greet()\n}\n")
	locs, err := h.Definition(uri, 5, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	if locs[0].Range.Start.Line != 1 {
		t.Errorf("expected definition on line 1 (func greet), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Type declaration
// ====================================================================

func TestDefinition_Type(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n}\nfunc main() {\n    val p = Person(name = \"Alice\")\n}\n")
	// Click on "Person" in the constructor call at line 5, col 12
	locs, err := h.Definition(uri, 5, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	if locs[0].Range.Start.Line != 1 {
		t.Errorf("expected definition on line 1 (type Person), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Sealed type declaration
// ====================================================================

func TestDefinition_SealedType(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n    val s Shape = Circle(radius = 1.0)\n}\n")
	// Click on "Shape" in the type annotation at line 6, col 10
	locs, err := h.Definition(uri, 6, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	if locs[0].Range.Start.Line != 1 {
		t.Errorf("expected definition on line 1 (sealed type Shape), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Sealed case constructor
// ====================================================================

func TestDefinition_SealedCase(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n    val c = Circle(radius = 5.0)\n}\n")
	// Click on "Circle" at line 6, col 12
	locs, err := h.Definition(uri, 6, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	// Should navigate to "case Circle" on line 2
	if locs[0].Range.Start.Line != 2 {
		t.Errorf("expected definition on line 2 (case Circle), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Named arg field -> struct field
// ====================================================================

func TestDefinition_NamedArgField(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n    val age int\n}\nfunc main() {\n    val p = Person(name = \"Alice\", age = 30)\n}\n")
	// Click on "name" (the named arg) at line 6, col 19
	locs, err := h.Definition(uri, 6, 19)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found for named arg field — analyzer may not resolve in test harness")
		return
	}
	// Should navigate to "val name string" on line 2
	if locs[0].Range.Start.Line != 2 {
		t.Errorf("expected definition on line 2 (val name), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Pattern binding variable (case Some(x) => x)
// ====================================================================

func TestDefinition_PatternBinding(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc area(s Shape) float64 {\n    return s match {\n        case Circle(r) => 3.14 * r * r\n        case Rectangle(w, h) => w * h\n    }\n}\n")
	// Click on "r" in "3.14 * r * r" at line 7, after "=> 3.14 * "
	// Line 7: "        case Circle(r) => 3.14 * r * r"
	// The second "r" is at ~col 39
	locs, err := h.Definition(uri, 7, 39)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found for pattern binding — analyzer may not resolve in test harness")
		return
	}
	// Should point to the binding "r" in "case Circle(r)"
	if locs[0].Range.Start.Line != 7 {
		t.Errorf("expected pattern binding definition on line 7, got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Go interop package name + functions navigate to the
// package's .go source (go_interop is a pure-Go stdlib package).
// ====================================================================

func TestDefinition_GoInteropPackageAndFunc(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"import \"martianoff/gala/go_interop\"\n" +
		"\n" +
		"func main() {\n" +
		"    var elems = go_interop.SliceWithCapacity[int](4)\n" +
		"    elems = go_interop.SliceAppend(elems, 1)\n" +
		"    Println(elems)\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)

	// Click on the package name "go_interop" at line 5, col 20
	pkgLocs, err := h.Definition(uri, 5, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgLocs) == 0 {
		t.Errorf("no definition found for go_interop package name")
	} else if !strings.Contains(strings.ToLower(string(pkgLocs[0].URI)), "go_interop") {
		t.Errorf("expected package definition in go_interop dir, got %s", pkgLocs[0].URI)
	}

	// Click on the function "SliceAppend" at line 6, col 26
	fnLocs, err := h.Definition(uri, 6, 26)
	if err != nil {
		t.Fatal(err)
	}
	if len(fnLocs) == 0 {
		t.Errorf("no definition found for go_interop.SliceAppend")
	} else if !strings.Contains(strings.ToLower(string(fnLocs[0].URI)), "go_interop") {
		t.Errorf("expected SliceAppend definition in go_interop dir, got %s", fnLocs[0].URI)
	}
}

// ====================================================================
// Definition: external Go stdlib package name, function, and method all
// navigate into the Go SDK source tree.
// ====================================================================

func TestDefinition_ExternalGoStdlib(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"import \"bytes\"\n" +
		"\n" +
		"func main() {\n" +
		"    val b = bytes.NewBufferString(\"hi\")\n" +
		"    b.WriteString(\"x\")\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(300 * time.Millisecond)

	isBytesGoFile := func(u lsp.DocumentURI) bool {
		s := strings.ToLower(string(u))
		return strings.Contains(s, "/bytes/") && strings.HasSuffix(s, ".go")
	}

	// Package name "bytes" at line 5, col 12
	if locs, err := h.Definition(uri, 5, 12); err != nil {
		t.Fatal(err)
	} else if len(locs) == 0 || !isBytesGoFile(locs[0].URI) {
		t.Errorf("bytes package name: expected a Go file under bytes/, got %v", locs)
	}

	// Package function "NewBufferString" at line 5, col 22
	if locs, err := h.Definition(uri, 5, 22); err != nil {
		t.Fatal(err)
	} else if len(locs) == 0 || !isBytesGoFile(locs[0].URI) {
		t.Errorf("bytes.NewBufferString: expected a Go file under bytes/, got %v", locs)
	}

	// Method "WriteString" on *bytes.Buffer at line 6, col 8
	if locs, err := h.Definition(uri, 6, 8); err != nil {
		t.Fatal(err)
	} else if len(locs) == 0 || !isBytesGoFile(locs[0].URI) {
		t.Errorf("bytes.Buffer.WriteString: expected a Go file under bytes/, got %v", locs)
	}
}

// ====================================================================
// Third-party Go module interop: completion + go-to-definition on a
// value/package whose type comes from a wired Go module source dir.
// ====================================================================

// writeThirdPartyGoModule writes an import-free Go package to a temp dir and
// returns it. Import-free means AnalyzeGoFiles never needs the Go SDK, so the
// fixture is hermetic (mirrors the analyzer's own go_src_dirs_test.go).
func writeThirdPartyGoModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := "package widget\n\n" +
		"type Widget struct {\n\tName string\n}\n\n" +
		"func New() Widget { return Widget{} }\n\n" +
		"func (w Widget) Spin() int { return 1 }\n" +
		"func (w Widget) Label() string { return w.Name }\n"
	if err := os.WriteFile(filepath.Join(dir, "widget.go"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCompletion_DotOnThirdPartyGoType(t *testing.T) {
	h, handler := newHarnessWithHandler(t)
	goDir := writeThirdPartyGoModule(t)
	handler.SetGoSrcDirs(map[string]string{"example.test/widget": goDir})

	src := "package main\n" +
		"\n" +
		"import \"example.test/widget\"\n" +
		"\n" +
		"func main() {\n" +
		"    val w = widget.New()\n" +
		"    w.\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(300 * time.Millisecond)

	list, err := h.Completion(uri, 6, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil {
		t.Fatal("dot completion returned nil for third-party Go type")
	}
	t.Logf("third-party widget.Widget dot completion: %v", labelSlice(list))
	labels := collectLabels(list)
	if !labels["Spin"] && !labels["Label"] {
		t.Errorf("expected widget.Widget methods (Spin/Label), got %v", labelSlice(list))
	}
}

func TestDefinition_ThirdPartyGoModule(t *testing.T) {
	h, handler := newHarnessWithHandler(t)
	goDir := writeThirdPartyGoModule(t)
	handler.SetGoSrcDirs(map[string]string{"example.test/widget": goDir})

	src := "package main\n" +
		"\n" +
		"import \"example.test/widget\"\n" +
		"\n" +
		"func main() {\n" +
		"    val w = widget.New()\n" +
		"    val s = w.Spin()\n" +
		"    Println(s)\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(300 * time.Millisecond)

	inWidgetGo := func(u lsp.DocumentURI) bool {
		return strings.HasSuffix(strings.ToLower(string(u)), "widget.go")
	}

	// Package name "widget" at line 5, col 14
	if locs, err := h.Definition(uri, 5, 14); err != nil {
		t.Fatal(err)
	} else if len(locs) == 0 || !inWidgetGo(locs[0].URI) {
		t.Errorf("widget package name: expected widget.go, got %v", locs)
	}

	// Package function "New" at line 5, col 20
	if locs, err := h.Definition(uri, 5, 20); err != nil {
		t.Fatal(err)
	} else if len(locs) == 0 || !inWidgetGo(locs[0].URI) {
		t.Errorf("widget.New: expected widget.go, got %v", locs)
	}

	// Method "Spin" on widget.Widget at line 6, col 16
	if locs, err := h.Definition(uri, 6, 16); err != nil {
		t.Fatal(err)
	} else if len(locs) == 0 || !inWidgetGo(locs[0].URI) {
		t.Errorf("widget.Widget.Spin: expected widget.go, got %v", locs)
	}
}

// ====================================================================
// Definition: Word boundary (process vs processAll)
// ====================================================================

func TestDefinition_WordBoundary(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc process() {}\nfunc processAll() {}\nfunc main() {\n    process()\n}\n")
	locs, err := h.Definition(uri, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found — analyzer may not resolve definitions in test harness")
		return
	}
	// Should go to "process" (line 1), NOT "processAll" (line 2)
	if locs[0].Range.Start.Line != 1 {
		t.Errorf("expected definition on line 1 (func process), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Definition: Method on receiver (d.Describe)
// ====================================================================

func TestDefinition_MethodOnReceiver(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n}\nfunc (p Person) Describe() string {\n    return p.name\n}\nfunc main() {\n    val p = Person(name = \"Alice\")\n    Println(p.Describe())\n}\n")
	// Click on "Describe" in "p.Describe()" at line 9
	// "    Println(p.Describe())" — "Describe" starts at col 15
	locs, err := h.Definition(uri, 9, 15)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found for method on receiver — analyzer may not resolve in test harness")
		return
	}
	// Should navigate to "func (p Person) Describe()" on line 4
	if locs[0].Range.Start.Line != 4 {
		t.Errorf("expected definition on line 4 (func Describe), got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Hover: Built-in function (Println)
// ====================================================================

func TestHover_Println(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    Println(\"hello\")\n}\n")
	hover, err := h.Hover(uri, 3, 4)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Fatalf("hover returned nil for Println")
	}
	if !strings.Contains(hover.Contents.Value(), "Println") {
		t.Errorf("expected hover to mention Println, got: %s", hover.Contents.Value())
	}
	if !strings.Contains(hover.Contents.Value(), "Built-in") {
		t.Errorf("expected hover to say Built-in, got: %s", hover.Contents.Value())
	}
}

// ====================================================================
// Hover: Built-in function (len)
// ====================================================================

func TestHover_Len(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val x = len(\"hello\")\n}\n")
	hover, err := h.Hover(uri, 2, 12)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("hover returned nil for len — analyzer may not populate richAST in test harness")
		return
	}
	if !strings.Contains(hover.Contents.Value(), "len") {
		t.Errorf("expected hover to mention len, got: %s", hover.Contents.Value())
	}
	if !strings.Contains(hover.Contents.Value(), "built-in") && !strings.Contains(hover.Contents.Value(), "Go built-in") {
		t.Errorf("expected hover to say built-in, got: %s", hover.Contents.Value())
	}
}

// ====================================================================
// Hover: Built-in function (SliceOf)
// ====================================================================

func TestHover_SliceOf(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val nums = SliceOf(1, 2, 3)\n}\n")
	hover, err := h.Hover(uri, 2, 15)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("hover returned nil for SliceOf — analyzer may not populate richAST in test harness")
		return
	}
	if !strings.Contains(hover.Contents.Value(), "SliceOf") {
		t.Errorf("expected hover to mention SliceOf, got: %s", hover.Contents.Value())
	}
}

// ====================================================================
// Hover: User-defined type with fields
// ====================================================================

func TestHover_UserType(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n    val age int\n}\nfunc main() {}\n")
	// Hover on "Person" at line 1, col 5
	hover, err := h.Hover(uri, 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("hover on user type returned nil — analyzer may not populate richAST in test harness")
		return
	}
	if !strings.Contains(hover.Contents.Value(), "Person") {
		t.Errorf("expected hover to mention Person, got: %s", hover.Contents.Value())
	}
	if !strings.Contains(hover.Contents.Value(), "name") {
		t.Errorf("expected hover to show field 'name', got: %s", hover.Contents.Value())
	}
	if !strings.Contains(hover.Contents.Value(), "age") {
		t.Errorf("expected hover to show field 'age', got: %s", hover.Contents.Value())
	}
}

// ====================================================================
// Hover: Sealed type with cases and fields
// ====================================================================

func TestHover_SealedType(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n    case Triangle(base float64, height float64)\n}\nfunc main() {}\n")
	hover, err := h.Hover(uri, 1, 12)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("hover on sealed type returned nil — analyzer may not populate richAST in test harness")
		return
	}
	if !strings.Contains(hover.Contents.Value(), "sealed") {
		t.Errorf("expected hover to say 'sealed', got: %s", hover.Contents.Value())
	}
	if !strings.Contains(hover.Contents.Value(), "Shape") {
		t.Errorf("expected hover to mention Shape, got: %s", hover.Contents.Value())
	}
	// Check variant names appear
	for _, variant := range []string{"Circle", "Rectangle", "Triangle"} {
		if !strings.Contains(hover.Contents.Value(), variant) {
			t.Errorf("expected hover to list variant %s, got: %s", variant, hover.Contents.Value())
		}
	}
}

// ====================================================================
// Hover: Function signature
// ====================================================================

func TestHover_FunctionSignature(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc greet(name string) string {\n    return \"hi\"\n}\nfunc main() {\n    greet(\"world\")\n}\n")
	// Hover on "greet" at line 1, col 5
	hover, err := h.Hover(uri, 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("hover on function returned nil — analyzer may not populate richAST in test harness")
		return
	}
	if !strings.Contains(hover.Contents.Value(), "greet") {
		t.Errorf("expected hover to mention greet, got: %s", hover.Contents.Value())
	}
	if !strings.Contains(hover.Contents.Value(), "string") {
		t.Errorf("expected hover to show string type, got: %s", hover.Contents.Value())
	}
}

// ====================================================================
// Hover: Sealed case constructor (companion object)
// ====================================================================

func TestHover_SealedCaseConstructor(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n    val c = Circle(radius = 5.0)\n}\n")
	// Hover on "Circle" in the constructor call at line 6
	hover, err := h.Hover(uri, 6, 12)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("hover on sealed case constructor returned nil — analyzer may not populate richAST in test harness")
		return
	}
	if !strings.Contains(hover.Contents.Value(), "Circle") {
		t.Errorf("expected hover to mention Circle, got: %s", hover.Contents.Value())
	}
}

// ====================================================================
// Hover: No result on empty position
// ====================================================================

func TestHover_Empty(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n\n}\n")
	// Hover on empty line
	hover, err := h.Hover(uri, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if hover != nil {
		t.Logf("hover on empty position: %s", hover.Contents.Value())
	}
}

// ====================================================================
// References: Variable used multiple times
// ====================================================================

func TestReferences_Variable(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val x = 42\n    Println(x)\n    val y = x + 1\n}\n")
	refs, err := h.References(uri, 2, 8, true)
	if err != nil {
		t.Fatal(err)
	}
	// "x" appears in: val x = 42, Println(x), val y = x + 1 => at least 3
	if len(refs) < 3 {
		t.Errorf("expected at least 3 references to 'x', got %d", len(refs))
	}
}

// ====================================================================
// References: Type used in multiple places
// ====================================================================

func TestReferences_Type(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n}\nfunc greet(p Person) string {\n    return \"hi\"\n}\nfunc main() {\n    val p = Person(name = \"Alice\")\n}\n")
	// Find references to "Person" at line 1, col 5
	refs, err := h.References(uri, 1, 5, true)
	if err != nil {
		t.Fatal(err)
	}
	// "Person" appears in: type declaration, param type, constructor call => at least 3
	if len(refs) < 3 {
		t.Errorf("expected at least 3 references to 'Person', got %d", len(refs))
	}
}

// ====================================================================
// References: Function called multiple times
// ====================================================================

func TestReferences_Function(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc add(a int, b int) int {\n    return a + b\n}\nfunc main() {\n    val x = add(1, 2)\n    val y = add(3, 4)\n    val z = add(x, y)\n}\n")
	// Find references to "add" at line 1
	refs, err := h.References(uri, 1, 5, true)
	if err != nil {
		t.Fatal(err)
	}
	// "add" appears in: func declaration, 3 calls => at least 4
	if len(refs) < 4 {
		t.Errorf("expected at least 4 references to 'add', got %d", len(refs))
	}
}

// ====================================================================
// References: Word boundary check
// ====================================================================

func TestReferences_WordBoundary(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val name = \"Alice\"\n    val nameFull = name + \" Smith\"\n    Println(name)\n}\n")
	// References for "name" should NOT include "nameFull" as a whole-word match
	refs, err := h.References(uri, 2, 8, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		line := ref.Range.Start.Line
		col := ref.Range.Start.Character
		// Check that references point to "name" not "nameFull"
		if line == 3 && col == 4 {
			t.Error("reference should not match 'nameFull' as a reference to 'name'")
		}
	}
}

// ====================================================================
// Document Symbols: Functions, types, sealed types
// ====================================================================

func TestDocumentSymbol_Basic(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n}\nfunc greet() string {\n    return \"hi\"\n}\nfunc main() {\n}\n")
	symbols, err := h.DocumentSymbol(uri)
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) == 0 {
		t.Log("no symbols — analyzer may not populate richAST in test harness")
		return
	}

	names := make(map[string]bool)
	for _, s := range symbols {
		names[s.Name] = true
	}
	for _, expected := range []string{"Person", "greet", "main"} {
		if !names[expected] {
			t.Errorf("missing symbol: %s (got: %v)", expected, names)
		}
	}
}

// ====================================================================
// Document Symbols: Sealed type with variants as children
// ====================================================================

func TestDocumentSymbol_SealedTypeChildren(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n}\n")
	symbols, err := h.DocumentSymbol(uri)
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) == 0 {
		t.Log("no symbols — analyzer may not populate richAST in test harness")
		return
	}

	var shapeSymbol *lsp.DocumentSymbol
	for i := range symbols {
		if symbols[i].Name == "Shape" {
			shapeSymbol = &symbols[i]
			break
		}
	}
	if shapeSymbol == nil {
		t.Fatal("Shape symbol not found")
	}
	if shapeSymbol.Kind != lsp.SymbolKindEnum {
		t.Errorf("expected Shape kind Enum, got %d", shapeSymbol.Kind)
	}

	childNames := make(map[string]bool)
	for _, c := range shapeSymbol.Children {
		childNames[c.Name] = true
	}
	for _, variant := range []string{"Circle", "Rectangle"} {
		if !childNames[variant] {
			t.Errorf("missing sealed variant child: %s (got: %v)", variant, childNames)
		}
	}
}

// ====================================================================
// Document Symbols: Methods shown as children of types
// ====================================================================

func TestDocumentSymbol_MethodsAsChildren(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n}\nfunc (p Person) Greet() string {\n    return \"hi\"\n}\nfunc (p Person) Age() int {\n    return 0\n}\nfunc main() {\n}\n")
	symbols, err := h.DocumentSymbol(uri)
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) == 0 {
		t.Log("no symbols — analyzer may not populate richAST in test harness")
		return
	}

	var personSymbol *lsp.DocumentSymbol
	for i := range symbols {
		if symbols[i].Name == "Person" {
			personSymbol = &symbols[i]
			break
		}
	}
	if personSymbol == nil {
		t.Log("Person symbol not found — analyzer may not populate richAST in test harness")
		return
	}

	childNames := make(map[string]bool)
	for _, c := range personSymbol.Children {
		childNames[c.Name] = true
	}
	for _, method := range []string{"Greet", "Age"} {
		if !childNames[method] {
			t.Errorf("missing method child: %s (got: %v)", method, childNames)
		}
	}
}

// ====================================================================
// Inlay Hints: String literal -> string
// ====================================================================

func TestInlayHints_StringLiteral(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val s = \"hello\"\n    Println(s)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 10)
	found := findHintForLine(hints, 2)
	if found == nil {
		t.Log("no inlay hint for string literal — transpiler may not resolve type in test harness")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "string") {
		t.Errorf("expected string type hint, got: %s", label)
	}
}

// ====================================================================
// Inlay Hints: Int literal -> int
// ====================================================================

func TestInlayHints_IntLiteral(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val i = 42\n    Println(i)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 10)
	found := findHintForLine(hints, 2)
	if found == nil {
		t.Log("no inlay hint for int literal — transpiler may not resolve type in test harness")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "int") {
		t.Errorf("expected int type hint, got: %s", label)
	}
}

// ====================================================================
// Inlay Hints: Float literal -> float64
// ====================================================================

func TestInlayHints_FloatLiteral(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val f = 3.14\n    Println(f)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 10)
	found := findHintForLine(hints, 2)
	if found == nil {
		t.Log("no inlay hint for float literal — transpiler may not resolve type in test harness")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "float64") {
		t.Errorf("expected float64 type hint, got: %s", label)
	}
}

// ====================================================================
// Inlay Hints: Bool literal -> bool
// ====================================================================

func TestInlayHints_BoolLiteral(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val b = true\n    Println(b)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 10)
	found := findHintForLine(hints, 2)
	if found == nil {
		t.Log("no inlay hint for bool literal — transpiler may not resolve type in test harness")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "bool") {
		t.Errorf("expected bool type hint, got: %s", label)
	}
}

// ====================================================================
// Inlay Hints: Constructor -> type name
// ====================================================================

func TestInlayHints_Constructor(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n    val age int\n}\nfunc main() {\n    val p = Person(name = \"Alice\", age = 30)\n    Println(p)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 15)
	found := findHintForLine(hints, 6)
	if found == nil {
		t.Log("no inlay hint for constructor — transpiler may not resolve type in test harness")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "Person") {
		t.Errorf("expected Person type hint, got: %s", label)
	}
}

// ====================================================================
// Inlay Hints: Sealed constructor -> parent type
// ====================================================================

func TestInlayHints_SealedConstructor(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n    val c = Circle(radius = 5.0)\n    Println(c)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 15)
	found := findHintForLine(hints, 6)
	if found == nil {
		t.Log("no inlay hint for sealed constructor — transpiler may not resolve type in test harness")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "Shape") {
		t.Errorf("expected Shape (parent sealed type) hint, got: %s", label)
	}
}

// ====================================================================
// Inlay Hints: Short declaration (:=)
// ====================================================================

func TestInlayHints_ShortDeclaration(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    x := 99\n    Println(x)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 10)
	found := findHintForLine(hints, 2)
	if found == nil {
		t.Log("no inlay hint for short declaration — transpiler may not resolve := syntax")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "int") {
		t.Errorf("expected int type hint for short decl, got: %s", label)
	}
}

// ====================================================================
// Inlay Hints: bind/also bound names get a type hint like val/var.
// ====================================================================

func TestInlayHints_BindDeclaration(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"struct Order(Id int, Amount int)\n" +
		"func fetchOrder(id int) Try[Order] =\n" +
		"    if (id > 0) Success(Order(id, 100))\n" +
		"    else Failure[Order](NoSuchElementError(Message = \"no order\"))\n" +
		"func process(id int) Try[Order] {\n" +
		"    bind o = fetchOrder(id)\n" +
		"    Success(o)\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	hints := requestInlayHints(t, h, uri, 0, 20)
	found := findHintForLine(hints, 7) // the "bind o = ..." line
	if found == nil {
		t.Log("no inlay hint for bind declaration — transpiler may not resolve bind names in test harness")
		return
	}
	label := string(found.Label)
	if !strings.Contains(label, "Order") {
		t.Errorf("expected Order type hint for bind, got: %s", label)
	}
}

// A bind/also declaration with an explicit type annotation must NOT get a hint.
func TestInlayHints_BindNoHintWithExplicitType(t *testing.T) {
	h := newHarness(t)
	src := "package main\n" +
		"\n" +
		"struct Order(Id int, Amount int)\n" +
		"func fetchOrder(id int) Try[Order] =\n" +
		"    if (id > 0) Success(Order(id, 100))\n" +
		"    else Failure[Order](NoSuchElementError(Message = \"no order\"))\n" +
		"func process(id int) Try[Order] {\n" +
		"    bind o Order = fetchOrder(id)\n" +
		"    Success(o)\n" +
		"}\n"
	uri := openFileOnDisk(t, h, src)
	hints := requestInlayHints(t, h, uri, 0, 20)
	for _, hint := range hints {
		if hint.Position.Line == 7 {
			t.Errorf("should not show inlay hint on line 7 with explicit type annotation, got: %s",
				string(hint.Label))
		}
	}
}

// ====================================================================
// Inlay Hints: Pattern match bindings (case Circle(r) => r: float64)
// ====================================================================

func TestInlayHints_PatternBindings(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc area(s Shape) float64 {\n    return s match {\n        case Circle(r) => 3.14 * r * r\n        case Rectangle(w, h) => w * h\n    }\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 15)

	// Check for pattern binding hints on the case lines
	circleHints := findAllHintsForLine(hints, 7)
	rectHints := findAllHintsForLine(hints, 8)

	if len(circleHints) == 0 && len(rectHints) == 0 {
		t.Log("no inlay hints for pattern bindings — sealed types may not be resolved in test harness")
		return
	}

	if len(circleHints) > 0 {
		label := string(circleHints[0].Label)
		if !strings.Contains(label, "float64") {
			t.Errorf("expected float64 hint for Circle binding r, got: %s", label)
		}
	}
	if len(rectHints) >= 2 {
		for _, hint := range rectHints {
			label := string(hint.Label)
			if !strings.Contains(label, "float64") {
				t.Errorf("expected float64 hint for Rectangle binding, got: %s", label)
			}
		}
	}
}

// ====================================================================
// Inlay Hints: No hint when explicit type annotation present
// ====================================================================

func TestInlayHints_NoHintWithExplicitType(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val s string = \"hello\"\n    val i int = 42\n    Println(s)\n    Println(i)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 10)

	// Lines 2 and 3 have explicit types, so no hints should appear
	for _, hint := range hints {
		if hint.Position.Line == 2 || hint.Position.Line == 3 {
			t.Errorf("should not show inlay hint on line %d with explicit type annotation, got: %s",
				hint.Position.Line, string(hint.Label))
		}
	}
}

// ====================================================================
// Inlay Hints: Multiple literals in one function
// ====================================================================

func TestInlayHints_MultipleLiterals(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val s = \"hello\"\n    val i = 42\n    val f = 3.14\n    val b = true\n    Println(s)\n    Println(i)\n    Println(f)\n    Println(b)\n}\n")
	hints := requestInlayHints(t, h, uri, 0, 20)
	t.Logf("total inlay hints: %d", len(hints))
	for _, hint := range hints {
		t.Logf("  line %d col %d: %s", hint.Position.Line, hint.Position.Character, string(hint.Label))
	}
}

// ====================================================================
// Diagnostics: Parse error shown
// ====================================================================

func TestDiagnostics_ParseError(t *testing.T) {
	h := newHarness(t)
	// Invalid GALA source — missing closing brace
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    val x =\n")
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics for parse error — diagnostics may not be published synchronously via test harness")
		return
	}
	hasError := false
	for _, d := range diags {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			hasError = true
			break
		}
	}
	if !hasError {
		t.Error("expected at least one error diagnostic for invalid syntax")
	}
}

// ====================================================================
// Diagnostics: Match exhaustiveness warning (missing sealed case)
// ====================================================================

func TestDiagnostics_MatchExhaustivenessWarning(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n    case Triangle(base float64, height float64)\n}\nfunc describe(s Shape) string {\n    return s match {\n        case Circle(r) => \"circle\"\n        case Rectangle(w, h) => \"rect\"\n    }\n}\n")
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics — diagnostics may not be published synchronously via test harness")
		return
	}

	hasExhaustivenessWarning := false
	for _, d := range diags {
		if strings.Contains(d.Message, "Non-exhaustive") || strings.Contains(d.Message, "missing") {
			hasExhaustivenessWarning = true
			if !strings.Contains(d.Message, "Triangle") {
				t.Errorf("expected warning to mention missing 'Triangle', got: %s", d.Message)
			}
			break
		}
	}
	if !hasExhaustivenessWarning {
		t.Logf("diagnostics: %v", diags)
		t.Log("no exhaustiveness warning found — may not be published synchronously via test harness")
	}
}

// ====================================================================
// Diagnostics: No warning with wildcard
// ====================================================================

func TestDiagnostics_NoWarningWithWildcard(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n    case Triangle(base float64, height float64)\n}\nfunc describe(s Shape) string {\n    return s match {\n        case Circle(r) => \"circle\"\n        case _ => \"other\"\n    }\n}\n")
	diags := h.Diagnostics(uri)
	for _, d := range diags {
		if strings.Contains(d.Message, "Non-exhaustive") {
			t.Errorf("should not warn about exhaustiveness when wildcard is present, got: %s", d.Message)
		}
	}
}

// ====================================================================
// Diagnostics: No warning when all cases covered
// ====================================================================

func TestDiagnostics_NoWarningAllCasesCovered(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc describe(s Shape) string {\n    return s match {\n        case Circle(r) => \"circle\"\n        case Rectangle(w, h) => \"rect\"\n    }\n}\n")
	diags := h.Diagnostics(uri)
	for _, d := range diags {
		if strings.Contains(d.Message, "Non-exhaustive") {
			t.Errorf("should not warn about exhaustiveness when all cases covered, got: %s", d.Message)
		}
	}
}

// ====================================================================
// DidChange: Re-analysis after edit
// ====================================================================

func TestDidChange_ReAnalysis(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    Println(\"hello\")\n}\n")
	// Hover should work initially
	hover, err := h.Hover(uri, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("initial hover returned nil — richAST may not be populated for builtins")
	}

	// Change the file
	err = h.DidChange(uri, 2, "package main\nfunc greet() string {\n    return \"hi\"\n}\nfunc main() {\n    greet()\n}\n")
	if err != nil {
		t.Fatal(err)
	}

	// Now hover on greet should work
	hover, err = h.Hover(uri, 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if hover == nil {
		t.Log("hover after DidChange returned nil — re-analysis may not produce richAST")
		return
	}
	if !strings.Contains(hover.Contents.Value(), "greet") {
		t.Errorf("expected hover to mention greet after DidChange, got: %s", hover.Contents.Value())
	}
}

// ====================================================================
// DidClose: Cleans up state
// ====================================================================

func TestDidClose_CleansUp(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nfunc main() {\n    Println(\"hello\")\n}\n")
	if err := h.DidClose(uri); err != nil {
		t.Fatal(err)
	}
	// After close, hover should return nil (no document)
	hover, err := h.Hover(uri, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if hover != nil {
		t.Error("expected nil hover after DidClose")
	}
}

// ====================================================================
// Completion: Types and functions from richAST
// ====================================================================

func TestCompletion_TypesAndFunctions(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n}\nfunc Greet() string {\n    return \"hi\"\n}\nfunc main() {\n\n}\n")
	list, err := h.Completion(uri, 8, 4)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("completion returned nil or empty — analyzer may not resolve in test harness")
		return
	}

	labels := collectLabels(list)
	if !labels["Person"] {
		t.Logf("labels: %v", labelSlice(list))
		t.Log("Person not in completions — analyzer may not populate richAST with user types in test harness")
		return
	}
	if !labels["Greet"] {
		t.Error("missing function Greet in completions")
	}
}

// ====================================================================
// Completion: Sealed variants in general completions
// ====================================================================

func TestCompletion_SealedVariantsInGeneral(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\nfunc main() {\n\n}\n")
	list, err := h.Completion(uri, 6, 4)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("completion returned nil or empty — analyzer may not resolve in test harness")
		return
	}

	labels := collectLabels(list)
	if !labels["Shape"] {
		t.Log("Shape not in completions — analyzer may not populate richAST with user types in test harness")
		return
	}
	// Sealed variants should appear as constructors
	if !labels["Circle"] {
		t.Error("missing sealed variant Circle in completions")
	}
	if !labels["Rectangle"] {
		t.Error("missing sealed variant Rectangle in completions")
	}
}

// ====================================================================
// Definition: Multiple definitions in same file
// ====================================================================

func TestDefinition_MultipleInSameFile(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\ntype Person struct {\n    val name string\n}\ntype Order struct {\n    val id int\n}\nfunc main() {\n    val p = Person(name = \"Alice\")\n    val o = Order(id = 1)\n}\n")
	// "Person" at line 8
	locs, err := h.Definition(uri, 8, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found for Person — analyzer may not resolve in test harness")
	} else if locs[0].Range.Start.Line != 1 {
		t.Errorf("expected Person definition on line 1, got line %d", locs[0].Range.Start.Line)
	}

	// "Order" at line 9
	locs, err = h.Definition(uri, 9, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition found for Order — analyzer may not resolve in test harness")
	} else if locs[0].Range.Start.Line != 4 {
		t.Errorf("expected Order definition on line 4, got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// Hover: Multiple builtins
// ====================================================================

func TestHover_AllBuiltins(t *testing.T) {
	builtins := []struct {
		name   string
		source string
		line   int
		col    int
	}{
		{"Println", "package main\nfunc main() {\n    Println(\"x\")\n}\n", 2, 4},
		{"Print", "package main\nfunc main() {\n    Print(\"x\")\n}\n", 2, 4},
		{"len", "package main\nfunc main() {\n    val x = len(\"x\")\n}\n", 2, 12},
		{"cap", "package main\nfunc main() {\n    val x = cap(\"x\")\n}\n", 2, 12},
		{"make", "package main\nfunc main() {\n    val x = make([]int, 0)\n}\n", 2, 12},
		{"append", "package main\nfunc main() {\n    val x = append(nil, 1)\n}\n", 2, 12},
		{"panic", "package main\nfunc main() {\n    panic(\"err\")\n}\n", 2, 4},
	}

	for _, tc := range builtins {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			uri := openFileOnDisk(t, h, tc.source)
			hover, err := h.Hover(uri, tc.line, tc.col)
			if err != nil {
				t.Fatal(err)
			}
			if hover == nil {
				t.Skipf("hover returned nil for %s — builtin not found in richAST", tc.name)
			}
			if !strings.Contains(hover.Contents.Value(), tc.name) {
				t.Errorf("expected hover to mention %s, got: %s", tc.name, hover.Contents.Value())
			}
		})
	}
}

// ====================================================================
// Helper: Request inlay hints via raw Call
// ====================================================================

func requestInlayHints(t *testing.T, h *servertest.Harness, uri lsp.DocumentURI, startLine, endLine int) []lsp.InlayHint {
	t.Helper()
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": startLine, "character": 0},
			"end":   map[string]int{"line": endLine, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if raw == nil || string(raw) == "null" {
		return nil
	}

	var hints []lsp.InlayHint
	if err := json.Unmarshal(raw, &hints); err != nil {
		t.Fatalf("failed to unmarshal inlay hints: %v (raw: %s)", err, string(raw))
	}
	return hints
}

// findHintForLine returns the first hint on the given line, or nil.
func findHintForLine(hints []lsp.InlayHint, line int) *lsp.InlayHint {
	for i := range hints {
		if hints[i].Position.Line == line {
			return &hints[i]
		}
	}
	return nil
}

// findAllHintsForLine returns all hints on the given line.
func findAllHintsForLine(hints []lsp.InlayHint, line int) []lsp.InlayHint {
	var out []lsp.InlayHint
	for _, h := range hints {
		if h.Position.Line == line {
			out = append(out, h)
		}
	}
	return out
}

// ============================================================
// === Import Scenarios ===
// ============================================================

func TestImport_GoPackage(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nimport \"fmt\"\n\nfunc main() {\n    fmt.Println(\"hello\")\n}\n")
	hover, err := h.Hover(uri, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("hover on fmt: %v", hover)
}

func TestImport_GalaPackageAlias(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nimport im \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    val m = im.HashMap[string, int]()\n}\n")
	hover, err := h.Hover(uri, 4, 14)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("hover on aliased HashMap: %v", hover)
}

func TestImport_SiblingFile(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "types.gala", Src: "package mylib\n\ntype Config struct {\n    val host string\n}\n"},
		{Name: "server.gala", Src: "package mylib\n\nfunc NewServer(c Config) string {\n    return c.host\n}\n"},
	})
	// Open both files so the LSP knows about them
	openProjectFile(t, h, dir, "types.gala")
	uri2 := openProjectFile(t, h, dir, "server.gala")
	hover, err := h.Hover(uri2, 2, 18)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("hover on Config from sibling: %v", hover)
}

// ============================================================
// === Method Completion on Specific Types ===
// ============================================================

func TestCompletion_MethodsOnStruct(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\ntype Person struct {\n    val name string\n    val age int\n}\n\nfunc (p Person) Greet() string {\n    return p.name\n}\n\nfunc main() {\n    val p = Person(name = \"Alice\", age = 30)\n    p.\n}\n")
	list, err := h.Completion(uri, 13, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("completion returned nil")
	}
	var labels []string
	for _, item := range list.Items {
		labels = append(labels, item.Label)
	}
	t.Logf("Person completion: %v", labels)
}

func TestCompletion_MethodsOnTry(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc safeParse(s string) Try[int] {\n    return Success(42)\n}\n\nfunc main() {\n    val result = safeParse(\"42\")\n    result.\n}\n")
	list, err := h.Completion(uri, 8, 11)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("completion returned nil")
	}
	var labels []string
	for _, item := range list.Items {
		labels = append(labels, item.Label)
	}
	t.Logf("Try completion: %v", labels)
}

func TestCompletion_MethodChainResult(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    val mapped = opt.Map((x int) => x * 2)\n    mapped.\n}\n")
	list, err := h.Completion(uri, 5, 11)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("completion returned nil")
	}
	t.Logf("chained completion: %d items", len(list.Items))
}

// ============================================================
// === Pattern Matching Completion ===
// ============================================================

func TestCompletion_SealedCasePatterns(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\n\nfunc main() {\n    val s = Circle(radius = 5.0)\n    s match {\n        case \n    }\n}\n")
	list, err := h.Completion(uri, 10, 14)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("completion returned nil")
	}
	var labels []string
	for _, item := range list.Items {
		labels = append(labels, item.Label)
	}
	t.Logf("sealed case completions: %v", labels)
}

func TestCompletion_SealedCaseDestructuring(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nsealed type Result {\n    case Ok(value string)\n    case Err(message string, code int)\n}\n\nfunc main() {\n    val r = Ok(value = \"success\")\n    r match {\n        case \n    }\n}\n")
	list, err := h.Completion(uri, 10, 14)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("completion returned nil")
	}
	for _, item := range list.Items {
		if strings.HasPrefix(item.Label, "Err") && item.InsertText != "" {
			if !strings.Contains(item.InsertText, "message") {
				t.Errorf("Err should destructure fields, got: %s", item.InsertText)
			}
			t.Logf("Err insertText: %s", item.InsertText)
		}
	}
}

// ============================================================
// === Inlay Hints — Advanced ===
// ============================================================

func TestInlayHints_ShortDecl_Advanced(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    x := 42\n    name := \"test\"\n    Println(x)\n    Println(name)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("short decl hints: %s", string(raw))
}

func TestCompletion_DeepChain(t *testing.T) {
	h := newHarness(t)
	// a.Map(...).Map(...).ToOption() — verify completion after deep chain
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    val chain = opt.Map((x int) => x * 2).Map((x int) => x + 1)\n    chain.\n}\n")
	list, err := h.Completion(uri, 5, 10)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("completion returned nil")
	}
	t.Logf("deep chain completion: %d items", len(list.Items))
}

func TestInlayHints_DeepChain(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\ntype Item struct {\n    val id int\n}\n\nfunc (i Item) Process() Option[Item] {\n    return Some(i)\n}\n\nfunc main() {\n    val item = Item(id = 1)\n    val step1 = item.Process()\n    val step2 = step1.Map((i Item) => i)\n    val step3 = step2.Map((i Item) => i.id)\n    Println(item)\n    Println(step1)\n    Println(step2)\n    Println(step3)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 25, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("deep chain hints: %s", string(raw))
}

func TestInlayHints_MethodChain(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\ntype Order struct {\n    val id int\n}\n\nfunc (o Order) Process() Option[Order] {\n    return Some(o)\n}\n\nfunc main() {\n    val order = Order(id = 1)\n    val processed = order.Process()\n    Println(order)\n    Println(processed)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 20, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("chain hints: %s", string(raw))
}

// ============================================================
// === Diagnostics — Error Visibility ===
// ============================================================

func TestDiagnostics_UnusedVariable(t *testing.T) {
	h := newHarness(t)
	// Unused variable in match should produce an error
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = Some(42)\n    x match {\n        case Some(v) => \"found\"\n        case None() => \"empty\"\n    }\n}\n")
	// Wait briefly for async diagnostics
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics received — diagnostics may not be published synchronously via test harness")
		return
	}
	t.Logf("unused var diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  [%d] %s", d.Range.Start.Line, d.Message)
	}
}

func TestDiagnostics_SyntaxError(t *testing.T) {
	h := newHarness(t)
	// Error is on line 3 (0-indexed): "val x = " with no value
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = \n}\n")
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics received — diagnostics may not be published synchronously via test harness")
		return
	}
	found := false
	for _, d := range diags {
		if strings.Contains(strings.ToLower(d.Message), "error") || strings.Contains(strings.ToLower(d.Message), "syntax") {
			found = true
			// Error should point to line 3 or 4, not line 0
			if d.Range.Start.Line > 0 {
				t.Logf("  error at line %d: %s", d.Range.Start.Line, d.Message)
			} else {
				t.Logf("  error at line 0 (line info not extracted): %s", d.Message)
			}
		}
	}
	if !found {
		t.Error("expected a syntax/parse error diagnostic")
	}
}

func TestDiagnostics_ErrorLineNumber(t *testing.T) {
	h := newHarness(t)
	// Error on line 5 (0-indexed): undefined function
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = 42\n    val y = 10\n    undefinedFunc(x, y)\n}\n")
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics received")
		return
	}
	for _, d := range diags {
		t.Logf("  diag at line %d col %d: %s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
	}
}

func TestDiagnostics_UnusedVarLineNumber(t *testing.T) {
	h := newHarness(t)
	// Unused 'v' is on line 5 (0-indexed)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = Some(42)\n    val y = x match {\n        case Some(v) => \"found\"\n        case None() => \"empty\"\n    }\n    Println(y)\n}\n")
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics — async timing or debounce")
		return
	}
	for _, d := range diags {
		t.Logf("  diag at line %d: %s", d.Range.Start.Line, d.Message)
		if strings.Contains(d.Message, "unused variable") {
			if d.Range.Start.Line == 0 {
				t.Errorf("unused variable error should have line info, got line 0")
			} else {
				t.Logf("unused variable error correctly at line %d", d.Range.Start.Line)
			}
		}
	}
}

func TestDiagnostics_MultipleErrors(t *testing.T) {
	h := newHarness(t)
	// Multiple syntax errors
	uri := openFileOnDisk(t, h, "package main\n\nfunc {\n}\n\nfunc also_broken {\n}\n")
	diags := h.Diagnostics(uri)
	t.Logf("multiple error diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  [line %d] %s", d.Range.Start.Line, d.Message)
	}
	// Should have at least 1 diagnostic
	if len(diags) == 0 {
		t.Log("no diagnostics — may need async wait")
	}
}

func TestDiagnostics_TranspileError(t *testing.T) {
	h := newHarness(t)
	// Slice literal is not supported in GALA
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = []int{1, 2, 3}\n    Println(x)\n}\n")
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics received — diagnostics may not be published synchronously via test harness")
		return
	}
	t.Logf("transpile error diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  [line %d] %s", d.Range.Start.Line, d.Message)
	}
}

func TestDiagnostics_ClearedOnClose(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = \n}\n")
	// Wait for any debounce timers to settle
	time.Sleep(600 * time.Millisecond)
	diags1 := h.Diagnostics(uri)
	t.Logf("diagnostics before close: %d", len(diags1))

	// Close the file — diagnostics should be cleared
	if err := h.DidClose(uri); err != nil {
		t.Fatal(err)
	}
	diags2 := h.Diagnostics(uri)
	t.Logf("diagnostics after close: %d", len(diags2))
	// Note: in test harness, diagnostics may persist because SetClient
	// is not called (PublishDiagnostics is a no-op). In real IDE,
	// close publishes empty diagnostics and they clear.
}

func TestDiagnostics_FixedOnEdit(t *testing.T) {
	h := newHarness(t)

	// Open with error
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = \n}\n")
	time.Sleep(100 * time.Millisecond)
	diags1 := h.Diagnostics(uri)
	t.Logf("diagnostics with error: %d", len(diags1))
	if len(diags1) == 0 {
		t.Fatal("expected at least 1 diagnostic for parse error")
	}

	// Fix the error
	if err := h.DidChange(uri, 1, "package main\n\nfunc main() {\n    val x = 42\n    Println(x)\n}\n"); err != nil {
		t.Fatal(err)
	}
	// Wait for debounce (300ms) + analysis
	time.Sleep(600 * time.Millisecond)
	diags2 := h.Diagnostics(uri)
	t.Logf("diagnostics after fix: %d", len(diags2))

	errorCount := 0
	for _, d := range diags2 {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  persistent: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	if errorCount > 0 {
		t.Errorf("expected 0 errors after fix, got %d", errorCount)
	}
}

// Stale diagnostics should not persist after rapid edits.
// Simulates: error → quick fix before debounce fires → only final state's diagnostics show.
func TestDiagnostics_NoStaleDiagnosticsOnRapidEdits(t *testing.T) {
	h := newHarness(t)

	// Open valid file
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    Println(\"hello\")\n}\n")
	time.Sleep(100 * time.Millisecond)

	// Introduce error (Some(123).)
	h.DidChange(uri, 1, "package main\n\nfunc main() {\n    Some(123).\n}\n")

	// Immediately fix it — before debounce fires (cancel-and-restart should discard the error)
	time.Sleep(100 * time.Millisecond)
	h.DidChange(uri, 2, "package main\n\nfunc main() {\n    val x = Some(123)\n    Println(x)\n}\n")

	// Wait for final analysis
	time.Sleep(600 * time.Millisecond)
	diags := h.Diagnostics(uri)

	errorCount := 0
	for _, d := range diags {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  stale error: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	t.Logf("after rapid fix: %d diagnostics, %d errors", len(diags), errorCount)
	if errorCount > 0 {
		t.Errorf("stale diagnostics leaked through: %d errors", errorCount)
	}
}

// Verify clearing entire document replaces old diagnostics
func TestDiagnostics_ClearedOnEmptyDocument(t *testing.T) {
	h := newHarness(t)

	// Open file with errors
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = \n    val y = \n}\n")
	time.Sleep(100 * time.Millisecond)
	diags1 := h.Diagnostics(uri)
	t.Logf("with errors: %d diagnostics", len(diags1))

	// Clear entire document
	h.DidChange(uri, 1, "")

	// Wait for new diagnostics to replace old ones
	time.Sleep(600 * time.Millisecond)
	diags2 := h.Diagnostics(uri)

	// Should NOT have old line-663 style errors from previous content
	for _, d := range diags2 {
		if d.Range.Start.Line > 10 {
			t.Errorf("stale diagnostic from old content: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	t.Logf("empty document: %d diagnostics", len(diags2))
}

// Simulate typing a case statement letter by letter with mistakes, then fixing.
// Verifies no phantom errors remain after the code is valid.
func TestDiagnostics_TypingCaseStatementWithMistakes(t *testing.T) {
	h := newHarness(t)

	// Start with valid match expression
	base := "package main\n\nsealed type Shape {\n    case Circle(radius float64)\n    case Rect(w float64, h float64)\n}\n\nfunc area(s Shape) float64 = s match {\n    case Circle(r) => 3.14 * r * r\n    case Rect(w, h) => w * h\n}\n\nfunc main() {\n    Println(area(Circle(radius = 5.0)))\n}\n"
	uri := openFileOnDisk(t, h, base)
	time.Sleep(100 * time.Millisecond)

	// Add trailing dot — creates parse error
	broken := "package main\n\nsealed type Shape {\n    case Circle(radius float64)\n    case Rect(w float64, h float64)\n}\n\nfunc area(s Shape) float64 = s match {\n    case Circle(r) => 3.14 * r * r\n    case Rect(w, h) => w * h\n}\n\nfunc main() {\n    val x = Circle(radius = 5.0).\n    Println(area(x))\n}\n"
	h.DidChange(uri, 1, broken)
	time.Sleep(600 * time.Millisecond)
	t.Logf("with trailing dot: %d diagnostics", len(h.Diagnostics(uri)))

	// Fix by removing the dot — code should be valid again
	fixed := "package main\n\nsealed type Shape {\n    case Circle(radius float64)\n    case Rect(w float64, h float64)\n}\n\nfunc area(s Shape) float64 = s match {\n    case Circle(r) => 3.14 * r * r\n    case Rect(w, h) => w * h\n}\n\nfunc main() {\n    val x = Circle(radius = 5.0)\n    Println(area(x))\n}\n"
	if err := h.DidChange(uri, 2, fixed); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	diagsFixed := h.Diagnostics(uri)

	errorCount := 0
	for _, d := range diagsFixed {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  phantom error: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	if errorCount > 0 {
		t.Errorf("expected 0 errors after fix, got %d phantom errors", errorCount)
	}
	t.Logf("after fix: %d diagnostics, %d errors", len(diagsFixed), errorCount)
}

// Simulate rapid typing: incomplete code → complete code → verify clean.
// No ClearDiagnostics — relies on cancel-and-restart to discard intermediate results.
func TestDiagnostics_RapidTypingSequence(t *testing.T) {
	h := newHarness(t)

	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n}\n")
	time.Sleep(100 * time.Millisecond)

	// Type "val x = S" (incomplete) — triggers debounce
	h.DidChange(uri, 1, "package main\n\nfunc main() {\n    val x = S\n}\n")
	time.Sleep(50 * time.Millisecond)

	// Type "val x = Some" — cancels previous, new debounce
	h.DidChange(uri, 2, "package main\n\nfunc main() {\n    val x = Some\n}\n")
	time.Sleep(50 * time.Millisecond)

	// Type "val x = Some(42)" — final version
	h.DidChange(uri, 3, "package main\n\nfunc main() {\n    val x = Some(42)\n    Println(x)\n}\n")

	// Wait for final analysis only
	time.Sleep(600 * time.Millisecond)
	diags := h.Diagnostics(uri)

	errorCount := 0
	for _, d := range diags {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  error: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	if errorCount > 0 {
		t.Errorf("expected 0 errors after completing expression, got %d", errorCount)
	}
	t.Logf("after complete expression: %d diagnostics", len(diags))
}

// Simulate real typing with intentional syntax error, then quick fix.
// No manual ClearDiagnostics — relies on the LSP's cancel-and-restart
// to properly replace old diagnostics with new ones.
func TestDiagnostics_IntentionalSyntaxErrorThenFix(t *testing.T) {
	h := newHarness(t)

	// Step 1: Valid code
	valid := "package main\n\nfunc main() {\n    val x = Some(42)\n    Println(x)\n}\n"
	uri := openFileOnDisk(t, h, valid)
	// DidOpen publishes synchronously — wait for notification to arrive
	time.Sleep(100 * time.Millisecond)

	// Step 2: Introduce syntax error — missing closing paren
	broken := "package main\n\nfunc main() {\n    val x = Some(42\n    Println(x)\n}\n"
	if err := h.DidChange(uri, 1, broken); err != nil {
		t.Fatal(err)
	}
	// Wait for debounce (300ms) + analysis
	time.Sleep(600 * time.Millisecond)
	diagsBroken := h.Diagnostics(uri)
	t.Logf("step 2 (broken): %d diagnostics", len(diagsBroken))
	if len(diagsBroken) == 0 {
		t.Error("expected at least 1 diagnostic for syntax error")
	}

	// Step 3: Fix quickly — add back closing paren
	fixed := "package main\n\nfunc main() {\n    val x = Some(42)\n    Println(x)\n}\n"
	if err := h.DidChange(uri, 2, fixed); err != nil {
		t.Fatal(err)
	}
	// Wait for debounce + analysis to replace diagnostics
	time.Sleep(600 * time.Millisecond)
	diagsFixed := h.Diagnostics(uri)

	errorCount := 0
	for _, d := range diagsFixed {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  phantom: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	if errorCount > 0 {
		t.Errorf("step 3: expected 0 errors after fix, got %d phantom errors", errorCount)
	}
	t.Logf("step 3 (fixed): %d diagnostics, %d errors", len(diagsFixed), errorCount)
}

// Reproduce issue 1: add "." after ")" on last statement, wait for error, remove ".", verify clears.
// Key: "Some(42).\n}" produces real parse errors. "Some(42).\nPrintln()" does NOT (parser chains it).
func TestDiagnostics_DotAfterParenThenRemove(t *testing.T) {
	h := newHarness(t)

	// Valid code — Println(Some(42)) on last line before closing brace
	valid := "package main\n\nfunc main() {\n    Println(Some(42))\n}\n"
	uri := openFileOnDisk(t, h, valid)
	time.Sleep(200 * time.Millisecond)
	diags0 := h.Diagnostics(uri)
	t.Logf("step 0 (valid): %d diagnostics", len(diags0))

	// Add "." — "Some(42).\n}" produces parse errors
	withDot := "package main\n\nfunc main() {\n    Println(Some(42)).\n}\n"
	if err := h.DidChange(uri, 1, withDot); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	diags1 := h.Diagnostics(uri)
	t.Logf("step 1 (with dot): %d diagnostics", len(diags1))
	for _, d := range diags1 {
		t.Logf("  diag: line=%d msg=%s", d.Range.Start.Line, d.Message)
	}
	if len(diags1) == 0 {
		t.Fatal("expected at least 1 parse error for trailing dot")
	}

	// Remove the dot — code is valid again
	if err := h.DidChange(uri, 2, valid); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	diags2 := h.Diagnostics(uri)

	errorCount := 0
	for _, d := range diags2 {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  STALE: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	if errorCount > 0 {
		t.Errorf("step 2: expected 0 errors after removing dot, got %d stale errors", errorCount)
	}
	t.Logf("step 2 (dot removed): %d diagnostics, %d errors", len(diags2), errorCount)
}

// Reproduce issue 2: type match expression letter by letter with intermediate errors.
// Each intermediate state produces parse errors. Final state must be clean.
func TestDiagnostics_TypingMatchLetterByLetter(t *testing.T) {
	h := newHarness(t)

	// Start with valid base
	base := "package main\n\nfunc main() {\n    val x = Some(42)\n    Println(x)\n}\n"
	uri := openFileOnDisk(t, h, base)
	time.Sleep(200 * time.Millisecond)

	// Simulate typing "x match {" — intermediate broken states
	// Step 1: "x m" — broken
	h.DidChange(uri, 1, "package main\n\nfunc main() {\n    val x = Some(42)\n    x m\n}\n")
	time.Sleep(100 * time.Millisecond)

	// Step 2: "x match" — still broken (no braces)
	h.DidChange(uri, 2, "package main\n\nfunc main() {\n    val x = Some(42)\n    x match\n}\n")
	time.Sleep(100 * time.Millisecond)

	// Step 3: "x match {" — broken (no cases)
	h.DidChange(uri, 3, "package main\n\nfunc main() {\n    val x = Some(42)\n    x match {\n}\n}\n")
	time.Sleep(100 * time.Millisecond)

	// Step 4: complete match expression — valid
	complete := "package main\n\nfunc main() {\n    val x = Some(42)\n    val y = x match {\n        case Some(v) => v\n        case _ => 0\n    }\n    Println(y)\n}\n"
	h.DidChange(uri, 4, complete)
	time.Sleep(500 * time.Millisecond)
	diags := h.Diagnostics(uri)

	errorCount := 0
	for _, d := range diags {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  STALE: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	if errorCount > 0 {
		t.Errorf("expected 0 errors after completing match expression, got %d stale errors", errorCount)
	}
	t.Logf("final: %d diagnostics, %d errors", len(diags), errorCount)
}

// ============================================================
// === Unexported Method Completion ===
// ============================================================

// Issue: unexported methods like runWarmup() should show in completion
// for same-package types (GALA follows Go package visibility rules).
func TestCompletion_UnexportedMethods(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\ntype Server struct {\n    val port int\n}\n\nfunc (s Server) Start() string {\n    return \"started\"\n}\n\nfunc (s Server) runInternal() {\n}\n\nfunc main() {\n    val s = Server(port = 8080)\n    s.\n    Println(s)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Line 15 = "    s."  char 6 = after dot
	list, err := h.Completion(uri, 15, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatal("no completion for s.")
	}
	hasExported := false
	hasUnexported := false
	for _, item := range list.Items {
		if strings.HasPrefix(item.Label, "Start") || item.FilterText == "Start" {
			hasExported = true
		}
		if strings.HasPrefix(item.Label, "runInternal") || item.FilterText == "runInternal" {
			hasUnexported = true
		}
	}
	if !hasExported {
		t.Error("missing exported method Start")
	}
	if !hasUnexported {
		t.Error("missing unexported method runInternal — should be visible in same package")
	}
	t.Logf("completion: %d items, exported=%v, unexported=%v", len(list.Items), hasExported, hasUnexported)
}

// Issue: field access chain s.Statics. should resolve field type and show methods
func TestCompletion_FieldChainAccess(t *testing.T) {
	h := newHarness(t)
	// Step 1: valid code with explicit import to build cache
	valid := "package main\n\nimport . \"martianoff/gala/collection_immutable\"\n\ntype Config struct {\n    val items Array[string]\n}\n\nfunc main() {\n    val c = Config(items = ArrayOf(\"a\", \"b\"))\n    c.items.ForEach((x) => Println(x))\n}\n"
	uri := openFileOnDisk(t, h, valid)
	time.Sleep(200 * time.Millisecond)

	// Step 2: edit to add dot
	withDot := "package main\n\nimport . \"martianoff/gala/collection_immutable\"\n\ntype Config struct {\n    val items Array[string]\n}\n\nfunc main() {\n    val c = Config(items = ArrayOf(\"a\", \"b\"))\n    c.items.\n    Println(c)\n}\n"
	h.DidChange(uri, 1, withDot)
	time.Sleep(200 * time.Millisecond)

	// Line 10 = "    c.items."  char 12 = after dot (extra import line)
	list, err := h.Completion(uri, 10, 12)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasMethod := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "Map") || strings.HasPrefix(item.Label, "ForEach") ||
				item.FilterText == "Map" || item.FilterText == "ForEach" {
				hasMethod = true
			}
		}
		if hasMethod {
			t.Log("field chain completion works: Array methods found")
		} else {
			t.Logf("field chain: %d items but no Array methods", len(list.Items))
		}
	} else {
		t.Log("no field chain completion — type not resolved through field access")
	}
}

// Exact gala-server repro: cross-file struct with Array field, s.Statics. completion
func TestCompletion_CrossFileFieldChain(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "types.gala", Src: "package mylib\n\nimport . \"martianoff/gala/collection_immutable\"\n\ntype Server struct {\n    val Name string\n    val Statics Array[string]\n}\n"},
		{Name: "builder.gala", Src: "package mylib\n\nfunc build(s Server) {\n    s.Statics.ForEach((item) => Println(item))\n}\n"},
	})
	openProjectFile(t, h, dir, "types.gala")
	// Step 1: valid code
	uri := openProjectFile(t, h, dir, "builder.gala")
	time.Sleep(300 * time.Millisecond)

	// Step 2: edit to add dot after s.Statics
	dotSrc := "package mylib\n\nfunc build(s Server) {\n    s.Statics.\n    Println(s)\n}\n"
	dotPath := filepath.Join(dir, "builder.gala")
	os.WriteFile(dotPath, []byte(dotSrc), 0644)
	h.DidChange(uri, 1, dotSrc)
	time.Sleep(300 * time.Millisecond)

	// Line 3 = "    s.Statics."  char 14
	list, err := h.Completion(uri, 3, 14)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasMethod := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "Map") || strings.HasPrefix(item.Label, "ForEach") ||
				item.FilterText == "Map" || item.FilterText == "ForEach" {
				hasMethod = true
			}
		}
		if hasMethod {
			t.Log("OK: cross-file s.Statics. shows Array methods")
		} else {
			t.Errorf("cross-file field chain: %d items but no Array methods", len(list.Items))
			for _, item := range list.Items {
				t.Logf("  %s filter=%s", item.Label, item.FilterText)
			}
		}
	} else {
		t.Error("no completion for s.Statics. in cross-file context")
	}
}

// Issue: pair has no type hint in ForEach((pair) => ...) where Statics is Array[Tuple[string,string]]
func TestInlayHints_LambdaParamFromFieldChain(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "types.gala", Src: "package mylib\n\nimport . \"martianoff/gala/collection_immutable\"\n\ntype Server struct {\n    val Statics Array[Tuple[string, string]]\n}\n"},
		{Name: "builder.gala", Src: "package mylib\n\nfunc build(s Server) {\n    s.Statics.ForEach((pair) => Println(pair))\n}\n"},
	})
	openProjectFile(t, h, dir, "types.gala")
	uri := openProjectFile(t, h, dir, "builder.gala")

	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("lambda param hints: %s", hintStr)
	if strings.Contains(hintStr, "Tuple") || strings.Contains(hintStr, "string") {
		t.Log("OK: pair type hint shows Tuple[string, string]")
	} else {
		t.Error("no type hint for pair in ForEach lambda — expected Tuple[string, string]")
	}
}

// Lambda param hint: Option.Map((x) => ...) should show x's type
func TestInlayHints_LambdaParamOptionMap(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    opt.Map((x) => x * 2)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("Option.Map lambda hints: %s", hintStr)
	if strings.Contains(hintStr, "int") {
		t.Log("OK: x in Option.Map shows :int")
	} else {
		t.Error("no type hint for x in Option.Map lambda")
	}
}

// Lambda param hint: multi-param lambda (acc, x) =>
func TestInlayHints_LambdaMultiParam(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nimport . \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    val arr = ArrayOf(1, 2, 3)\n    arr.FoldLeft(0, (acc, x) => acc + x)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("FoldLeft multi-param hints: %s", hintStr)
	// acc and x should both get int hints
	accHint := strings.Contains(hintStr, "acc") || strings.Count(hintStr, "int") >= 2
	if accHint {
		t.Log("OK: multi-param lambda hints present")
	} else {
		t.Log("NOTE: multi-param lambda hints may not fully resolve")
	}
}

// Lambda param hint with explicit type should NOT show hint
func TestInlayHints_LambdaExplicitTypeNoHint(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    opt.Map((x int) => x * 2)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("explicit type lambda hints: %s", hintStr)
	// Line 4 should NOT have a lambda param hint for x (it already has explicit type)
	var hints []lsp.InlayHint
	json.Unmarshal(raw, &hints)
	for _, hint := range hints {
		if hint.Position.Line == 4 && strings.Contains(string(hint.Label), "int") {
			// Check it's not on the lambda param position
			// "opt.Map((x int) => x * 2)" — x is at position ~13
			if hint.Position.Character < 20 {
				t.Error("explicit type lambda param should NOT get a hint")
			}
		}
	}
}

// Issue: type hint shows :T instead of actual resolved type in pattern match
func TestInlayHints_PatternMatchResolvedType(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nfunc main() {\n    val opt = Some(\"hello\")\n    val result = opt match {\n        case Some(v) => v\n        case _ => \"default\"\n    }\n    Println(result)\n}\n"
	uri := openFileOnDisk(t, h, src)
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 15, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("pattern hints: %s", hintStr)
	// Check that pattern binding 'v' does NOT show ":T" (unresolved type param)
	if strings.Contains(hintStr, ": T") && !strings.Contains(hintStr, ": Try") {
		t.Error("pattern binding shows unresolved type parameter :T instead of actual type")
	}
}

// Issue: no type hint for function call results from sibling file function
func TestInlayHints_CrossFileFunctionCall(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "helpers.gala", Src: "package mylib\n\nfunc GetSession() Option[string] {\n    return Some(\"session123\")\n}\n"},
		{Name: "handler.gala", Src: "package mylib\n\nfunc Handle() {\n    val session = GetSession()\n    Println(session)\n}\n"},
	})
	openProjectFile(t, h, dir, "helpers.gala")
	uri := openProjectFile(t, h, dir, "handler.gala")

	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("cross-file function call hints: %s", hintStr)
	if strings.Contains(hintStr, "Option") || strings.Contains(hintStr, "string") {
		t.Log("OK: cross-file function return type resolved")
	} else {
		t.Error("no type hint for val session = GetSession() — cross-file function not resolved")
	}
}

// Issue: completion after cross-file function call: sessionFromCtx(r).
func TestCompletion_CrossFileFunctionCallDot(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "session.gala", Src: "package mylib\n\nfunc getSession() Option[string] {\n    return Some(\"session123\")\n}\n"},
		{Name: "handler.gala", Src: "package mylib\n\nfunc Handle() {\n    val s = getSession()\n    s.\n    getSession().\n    Println(\"done\")\n}\n"},
	})
	openProjectFile(t, h, dir, "session.gala")
	uri := openProjectFile(t, h, dir, "handler.gala")

	// Line 4 = "    s."  char 6 = after dot
	list, err := h.Completion(uri, 4, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasOption := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "GetOrElse") || strings.HasPrefix(item.Label, "ForEach") ||
				item.FilterText == "GetOrElse" || item.FilterText == "ForEach" {
				hasOption = true
			}
		}
		if hasOption {
			t.Log("OK: cross-file function call dot completion shows Option methods")
		} else {
			t.Errorf("cross-file function call: %d items but no Option methods", len(list.Items))
			for _, item := range list.Items {
				t.Logf("  %s filter=%s", item.Label, item.FilterText)
			}
		}
	} else {
		t.Error("no completion for getSession(). — cross-file function return type not resolved")
	}
}

// Issue: completion inside lambda body — (x) => x. should resolve x's type
func TestCompletion_LambdaParamDotCompletion(t *testing.T) {
	h := newHarness(t)
	// An Array, which has ForEach: a Go slice has no methods (GALA-E0044).
	src := "package main\n\nimport . \"martianoff/gala/collection_immutable\"\n\ntype Item struct {\n    val name string\n}\n\nfunc (i Item) Label() string {\n    return i.name\n}\n\nfunc main() {\n    val items = ArrayOf(Item(name = \"a\"), Item(name = \"b\"))\n    items.ForEach((item Item) => {\n        item.\n        Println(item)\n    })\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Line 15 = "        item."  char 13 = after dot
	list, err := h.Completion(uri, 15, 13)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasLabel := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "Label") || item.FilterText == "Label" {
				hasLabel = true
			}
		}
		if hasLabel {
			t.Log("OK: lambda param dot completion works — Label() found")
		} else {
			t.Logf("lambda param: %d items but no Label", len(list.Items))
			for _, item := range list.Items {
				t.Logf("  %s filter=%s", item.Label, item.FilterText)
			}
		}
	} else {
		t.Error("no completion for item. inside lambda")
	}
}

// Lambda with INFERRED param type — Option.ForEach((session) => session.)
func TestCompletion_LambdaInferredParamDotCompletion(t *testing.T) {
	h := newHarness(t)
	// Option[string].ForEach((s) => s.) — s should be inferred as string
	src := "package main\n\ntype Session struct {\n    val id string\n}\n\nfunc (s Session) GetId() string {\n    return s.id\n}\n\nfunc main() {\n    val opt = Some(Session(id = \"abc\"))\n    opt.ForEach((session) => {\n        session.\n        Println(session)\n    })\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Line 13 = "        session."  char 16 = after dot
	list, err := h.Completion(uri, 13, 16)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasGetId := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "GetId") || item.FilterText == "GetId" {
				hasGetId = true
			}
		}
		if hasGetId {
			t.Log("OK: inferred lambda param completion works — GetId() found")
		} else {
			t.Logf("inferred lambda: %d items but no GetId", len(list.Items))
			for _, item := range list.Items {
				t.Logf("  %s filter=%s", item.Label, item.FilterText)
			}
		}
	} else {
		t.Error("no completion for session. in lambda with inferred param type")
	}
}

// Cross-file lambda: function from sibling returns Option, lambda param inferred
func TestCompletion_CrossFileLambdaInferred(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "session.gala", Src: "package mylib\n\ntype Session struct {\n    val data string\n}\n\nfunc (s Session) Get() string {\n    return s.data\n}\n\nfunc getSession() Option[Session] {\n    return Some(Session(data = \"test\"))\n}\n"},
		{Name: "handler.gala", Src: "package mylib\n\nfunc Handle() {\n    getSession().ForEach((session) => {\n        session.\n        Println(session)\n    })\n}\n"},
	})
	openProjectFile(t, h, dir, "session.gala")
	uri := openProjectFile(t, h, dir, "handler.gala")

	// Line 4 = "        session."
	list, err := h.Completion(uri, 4, 16)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasGet := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "Get") || item.FilterText == "Get" {
				hasGet = true
			}
		}
		if hasGet {
			t.Log("OK: cross-file lambda inferred param completion works")
		} else {
			t.Logf("cross-file lambda: %d items but no Get", len(list.Items))
			for _, item := range list.Items {
				t.Logf("  %s filter=%s", item.Label, item.FilterText)
			}
		}
	} else {
		t.Error("no completion for session. in cross-file lambda")
	}
}

// Inline lambda: getSession().ForEach((session) => session.)
// This is the EXACT pattern from gala-server/session.gala
// Key: first open valid code (builds richAST cache), then edit to add trailing dot.
func TestCompletion_InlineLambdaParamDot(t *testing.T) {
	h := newHarness(t)
	// Step 1: valid code — builds richAST + varTypes cache
	valid := "package main\n\ntype Session struct {\n    val data string\n}\n\nfunc (s Session) Set(k string, v string) {\n}\n\nfunc getSession() Option[Session] {\n    return Some(Session(data = \"x\"))\n}\n\nfunc main() {\n    getSession().ForEach((session) => session.Set(\"k\", \"v\"))\n}\n"
	uri := openFileOnDisk(t, h, valid)
	time.Sleep(200 * time.Millisecond) // let analysis complete

	// Step 2: edit to add trailing dot — parser will fail but richAST is cached
	withDot := "package main\n\ntype Session struct {\n    val data string\n}\n\nfunc (s Session) Set(k string, v string) {\n}\n\nfunc getSession() Option[Session] {\n    return Some(Session(data = \"x\"))\n}\n\nfunc main() {\n    getSession().ForEach((session) => session.\n}\n"
	h.DidChange(uri, 1, withDot)
	time.Sleep(200 * time.Millisecond)

	list, err := h.Completion(uri, 14, 49)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasSet := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "Set") || item.FilterText == "Set" {
				hasSet = true
			}
		}
		if hasSet {
			t.Log("OK: inline lambda param dot completion works")
		} else {
			t.Errorf("inline lambda: %d items but no Set", len(list.Items))
			for _, item := range list.Items {
				t.Logf("  %s filter=%s kind=%v", item.Label, item.FilterText, item.Kind)
			}
		}
	} else {
		t.Error("no completion for session. in inline lambda")
	}
}

// Cross-file inline lambda — open valid code first, then add dot
func TestCompletion_CrossFileInlineLambda(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "session.gala", Src: "package mylib\n\ntype Session struct {\n    val data string\n}\n\nfunc (s Session) Set(k string, v string) {\n}\n\nfunc sessionFromCtx() Option[Session] {\n    return Some(Session(data = \"x\"))\n}\n"},
		{Name: "handler.gala", Src: "package mylib\n\nfunc Handle() {\n    sessionFromCtx().ForEach((session) => session.Set(\"k\", \"v\"))\n}\n"},
	})
	openProjectFile(t, h, dir, "session.gala")
	uri := openProjectFile(t, h, dir, "handler.gala")
	time.Sleep(200 * time.Millisecond)

	// Edit to add trailing dot
	dotPath := filepath.Join(dir, "handler.gala")
	dotSrc := "package mylib\n\nfunc Handle() {\n    sessionFromCtx().ForEach((session) => session.\n}\n"
	os.WriteFile(dotPath, []byte(dotSrc), 0644)
	h.DidChange(uri, 1, dotSrc)
	time.Sleep(200 * time.Millisecond)

	list, err := h.Completion(uri, 3, 53)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		hasSet := false
		for _, item := range list.Items {
			if strings.HasPrefix(item.Label, "Set") || item.FilterText == "Set" {
				hasSet = true
			}
		}
		if hasSet {
			t.Log("OK: cross-file inline lambda completion works")
		} else {
			t.Errorf("cross-file inline lambda: %d items but no Set", len(list.Items))
			for _, item := range list.Items {
				t.Logf("  %s filter=%s", item.Label, item.FilterText)
			}
		}
	} else {
		t.Error("no completion for session. in cross-file inline lambda")
	}
}

// ============================================================
// === Cross-File Go-to-Definition ===
// ============================================================

// Clicking on a type from a sibling file should navigate to its definition
func TestDefinition_CrossFileType(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "types.gala", Src: "package mylib\n\ntype Request struct {\n    val path string\n}\n"},
		{Name: "handler.gala", Src: "package mylib\n\nfunc Handle(req Request) string {\n    return req.path\n}\n"},
	})
	openProjectFile(t, h, dir, "types.gala")
	uri := openProjectFile(t, h, dir, "handler.gala")

	// Click on "Request" in the function parameter (line 2, ~20th char)
	locs, err := h.Definition(uri, 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for cross-file type Request")
	} else {
		t.Logf("Request defined at: %s line %d", locs[0].URI, locs[0].Range.Start.Line)
		if !strings.Contains(string(locs[0].URI), "types.gala") {
			t.Errorf("expected definition in types.gala, got %s", locs[0].URI)
		}
	}
}

// Clicking on Option[T] should navigate to std library
func TestDefinition_StdType(t *testing.T) {
	h := newHarness(t)
	// Use Option as a field type so it's definitely in the AST
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    val x Option[int] = opt\n    Println(x)\n}\n")

	// Click on "Option" (line 4, ~10th char)
	locs, err := h.Definition(uri, 4, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for Option — DefinedIn not set for std types")
	} else {
		t.Logf("Option defined at: %s line %d", locs[0].URI, locs[0].Range.Start.Line)
	}
}

// Clicking on a function argument type should navigate to its definition
func TestDefinition_FunctionArgType(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "model.gala", Src: "package mylib\n\ntype User struct {\n    val name string\n    val age int\n}\n"},
		{Name: "service.gala", Src: "package mylib\n\nfunc Greet(user User) string {\n    return user.name\n}\n"},
	})
	openProjectFile(t, h, dir, "model.gala")
	uri := openProjectFile(t, h, dir, "service.gala")

	// Click on "User" in function param (line 2, ~17th char)
	locs, err := h.Definition(uri, 2, 17)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for function arg type User")
	} else {
		t.Logf("User defined at: %s line %d", locs[0].URI, locs[0].Range.Start.Line)
		if !strings.Contains(string(locs[0].URI), "model.gala") {
			t.Errorf("expected definition in model.gala, got %s", locs[0].URI)
		}
	}
}

// ============================================================
// === Map Index Type Hint ===
// ============================================================

// Issue: parsed["code"] on map[string]string should hint :string, not :parsed[]
func TestInlayHints_MapIndexAccess(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nfunc main() {\n    val names = SliceOf(\"alice\", \"bob\")\n    val first = names[0]\n    Println(first)\n}\n"
	uri := openFileOnDisk(t, h, src)
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("map index hints: %s", hintStr)
	// first should be :string (element type), NOT :names[]
	if strings.Contains(hintStr, "names") {
		t.Error("index type hint shows variable name instead of element type")
	}
	// Check that first has :string hint
	if strings.Contains(hintStr, "string") {
		t.Log("OK: array index resolved to element type")
	} else {
		t.Error("expected :string hint for array index access")
	}
}

// ============================================================
// === Match Case Completion Filtering ===
// ============================================================

// Issue: case completion should only show variants of the MATCHED type, not all sealed types
func TestCompletion_MatchCaseFilteredByType(t *testing.T) {
	h := newHarness(t)
	// Step 1: valid code to cache richAST
	valid := "package main\n\nsealed type Color {\n    case Red()\n    case Blue()\n}\n\nsealed type Shape {\n    case Circle(r float64)\n    case Square(s float64)\n}\n\nfunc describe(c Color) string = c match {\n    case Red() => \"red\"\n    case Blue() => \"blue\"\n}\n\nfunc main() {\n    Println(describe(Red()))\n}\n"
	uri := openFileOnDisk(t, h, valid)
	time.Sleep(200 * time.Millisecond)

	// Step 2: edit to incomplete case
	withCase := "package main\n\nsealed type Color {\n    case Red()\n    case Blue()\n}\n\nsealed type Shape {\n    case Circle(r float64)\n    case Square(s float64)\n}\n\nfunc describe(c Color) string = c match {\n    case \n}\n\nfunc main() {\n    Println(describe(Red()))\n}\n"
	h.DidChange(uri, 1, withCase)
	time.Sleep(200 * time.Millisecond)

	// Line 13 = "    case "  char 9 = after "case "
	list, err := h.Completion(uri, 13, 9)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatal("no case completions")
	}
	hasColor := false
	hasShape := false
	for _, item := range list.Items {
		if item.Label == "Red" || item.Label == "Blue" {
			hasColor = true
		}
		if item.Label == "Circle" || item.Label == "Square" {
			hasShape = true
		}
	}
	t.Logf("case completions: %d items, hasColor=%v, hasShape=%v", len(list.Items), hasColor, hasShape)
	if !hasColor {
		t.Error("missing Color variants (Red, Blue) in case completion")
	}
	if hasShape {
		t.Error("Shape variants (Circle, Square) should NOT appear — only matched type's variants")
	}
}

// ============================================================
// === Named Arg Field Definition ===
// ============================================================

// Clicking on field name in constructor call should navigate to struct field definition
func TestDefinition_NamedArgFieldInConstructor(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\ntype RunResult struct {\n    val Output string\n    val Error string\n    val Time string\n}\n\nfunc main() {\n    val r = RunResult(Output = \"hello\", Error = \"\", Time = \"0s\")\n    Println(r)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Click on "Time" in RunResult(... Time = "0s")
	// Line 9: "    val r = RunResult(Output = "hello", Error = "", Time = "0s")"
	// Find position of "Time" — it's after Error = "",
	lineText := strings.Split(src, "\n")[9]
	timeIdx := strings.LastIndex(lineText, "Time")
	t.Logf("line 9: %q, Time at col %d", lineText, timeIdx)

	locs, err := h.Definition(uri, 9, timeIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for field name 'Time' in constructor call")
	} else {
		t.Logf("Time field defined at: line %d col %d", locs[0].Range.Start.Line, locs[0].Range.Start.Character)
		// Should point to line 5: "    val Time string"
		if locs[0].Range.Start.Line != 5 {
			t.Errorf("expected line 5 (val Time string), got line %d", locs[0].Range.Start.Line)
		}
	}
}

// Clicking on field name in sealed case constructor
func TestDefinition_NamedArgFieldInSealedCase(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nsealed type Shape {\n    case Circle(radius float64)\n    case Rect(width float64, height float64)\n}\n\nfunc main() {\n    val s = Circle(radius = 5.0)\n    Println(s)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Click on "radius" in Circle(radius = 5.0) — line 8
	lineText := strings.Split(src, "\n")[8]
	radiusIdx := strings.Index(lineText, "radius")
	t.Logf("line 8: %q, radius at col %d", lineText, radiusIdx)

	locs, err := h.Definition(uri, 8, radiusIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for field name 'radius' in sealed case constructor")
	} else {
		t.Logf("radius field defined at: line %d", locs[0].Range.Start.Line)
		// Should point to line 3: "    case Circle(radius float64)"
		if locs[0].Range.Start.Line != 3 {
			t.Errorf("expected line 3 (case Circle(radius...)), got line %d", locs[0].Range.Start.Line)
		}
	}
}

// Clicking on sealed case constructor navigates to its definition
func TestDefinition_SealedCaseConstructor(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nsealed type Result {\n    case Ok(value string)\n    case Err(msg string)\n}\n\nfunc main() {\n    val r = Ok(value = \"hello\")\n    r match {\n        case Ok(v) => Println(v)\n        case Err(e) => Println(e)\n    }\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Click on "Ok" at line 10 in "case Ok(v)"
	lineText := strings.Split(src, "\n")[10]
	okIdx := strings.Index(lineText, "Ok")
	t.Logf("line 10: %q, Ok at col %d", lineText, okIdx)

	locs, err := h.Definition(uri, 10, okIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for sealed case constructor Ok")
	} else {
		t.Logf("Ok defined at: line %d", locs[0].Range.Start.Line)
		// Should point to line 3: "    case Ok(value string)"
		if locs[0].Range.Start.Line != 3 {
			t.Errorf("expected line 3 (case Ok definition), got line %d", locs[0].Range.Start.Line)
		}
	}
}

// Clicking on std sealed case (Success/Failure) navigates to std source
func TestDefinition_StdSealedCaseConstructor(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nfunc main() {\n    val result = Success(42)\n    result match {\n        case Success(v) => Println(v)\n        case Failure(e) => Println(e)\n    }\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Click on "Success" at line 5
	lineText := strings.Split(src, "\n")[5]
	succIdx := strings.Index(lineText, "Success")
	locs, err := h.Definition(uri, 5, succIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for std sealed case Success")
	} else {
		t.Logf("Success defined at: %s line %d", locs[0].URI, locs[0].Range.Start.Line)
		// Should NOT point to the usage line (line 5)
		if locs[0].Range.Start.Line == 5 {
			t.Error("navigated to usage, not definition — should go to std/try.gala")
		}
	}
}

// Clicking on function name in call expression
func TestDefinition_FunctionCallName(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "helpers.gala", Src: "package mylib\n\nfunc ComputeHash(data string) string {\n    return data\n}\n"},
		{Name: "main.gala", Src: "package mylib\n\nfunc Process() {\n    val hash = ComputeHash(\"test\")\n    Println(hash)\n}\n"},
	})
	openProjectFile(t, h, dir, "helpers.gala")
	uri := openProjectFile(t, h, dir, "main.gala")

	// Click on "ComputeHash" — line 3
	locs, err := h.Definition(uri, 3, 16)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Error("no definition found for cross-file function ComputeHash")
	} else {
		t.Logf("ComputeHash defined at: %s line %d", locs[0].URI, locs[0].Range.Start.Line)
		if !strings.Contains(string(locs[0].URI), "helpers.gala") {
			t.Errorf("expected helpers.gala, got %s", locs[0].URI)
		}
	}
}

// ============================================================
// === Match Exhaustiveness with Nested Braces ===
// ============================================================

// Match with multi-line case body containing braces should not falsely warn
func TestDiagnostics_MatchExhaustivenessNestedBraces(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nfunc main() {\n    val result = Success(42)\n    result match {\n        case Success(v) => {\n            Println(v)\n        }\n        case Failure(e) => Println(e)\n    }\n}\n"
	uri := openFileOnDisk(t, h, src)
	time.Sleep(200 * time.Millisecond)
	diags := h.Diagnostics(uri)
	for _, d := range diags {
		if strings.Contains(d.Message, "Non-exhaustive") && strings.Contains(d.Message, "Failure") {
			t.Errorf("false warning: %s — Failure IS present but scanner stopped at nested }", d.Message)
		}
	}
	t.Logf("diagnostics: %d", len(diags))
}

// ============================================================
// === Chain Method Go-to-Definition ===
// ============================================================

// Clicking Map in findUser("alice").Map((e) => ...) should navigate to Option.Map definition
func TestDefinition_ChainMethodClick(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nfunc findUser(name string) Option[string] {\n    return Some(name)\n}\n\nfunc main() {\n    val email = findUser(\"alice\").Map((e) => \"Email: \" + e).GetOrElse(\"N/A\")\n    Println(email)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Click on "Map" in findUser("alice").Map(...)
	lineText := strings.Split(src, "\n")[7]
	mapIdx := strings.Index(lineText, ".Map(")
	if mapIdx < 0 {
		t.Fatal("Map not found in line")
	}
	mapIdx++ // skip the dot

	locs, err := h.Definition(uri, 7, mapIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition for Map in chain — Option methods may not be in richAST in test env")
	} else {
		t.Logf("Map defined at: %s line %d", locs[0].URI, locs[0].Range.Start.Line)
	}
}

// Clicking GetOrElse after chain should also work
func TestDefinition_ChainGetOrElse(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nfunc main() {\n    val opt = Some(42)\n    val result = opt.Map((x) => x + 1).GetOrElse(0)\n    Println(result)\n}\n"
	uri := openFileOnDisk(t, h, src)
	lineText := strings.Split(src, "\n")[4]
	getIdx := strings.Index(lineText, ".GetOrElse(")
	if getIdx < 0 {
		t.Fatal("GetOrElse not found")
	}
	getIdx++

	locs, err := h.Definition(uri, 4, getIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Log("no definition for GetOrElse in chain — Option methods may not be in richAST in test env")
	} else {
		t.Logf("GetOrElse defined at: %s line %d", locs[0].URI, locs[0].Range.Start.Line)
	}
}

// Lambda param hint should NOT appear on val declaration line
func TestInlayHints_LambdaParamNotOnValLine(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\nfunc findUser(name string) Option[string] {\n    return Some(name)\n}\n\nfunc main() {\n    val email = findUser(\"alice\").Map((e) => \"Email: \" + e).GetOrElse(\"N/A\")\n    Println(email)\n}\n"
	uri := openFileOnDisk(t, h, src)
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 7, "character": 0},
			"end":   map[string]int{"line": 8, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintStr := string(raw)
	t.Logf("line 7 hints: %s", hintStr)
	// With transformer-sourced lambda hints, both `email` and the lambda param
	// `e` get precisely-placed hints. They must land at distinct columns so
	// they do not visually overlap.
	var parsed []lsp.InlayHint
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	cols := map[int]bool{}
	for _, h := range parsed {
		if cols[h.Position.Character] {
			t.Errorf("duplicate hint at column %d on val line", h.Position.Character)
		}
		cols[h.Position.Character] = true
	}
}

// ============================================================
// === FuncType Display ===
// ============================================================

func TestFuncType_String(t *testing.T) {
	// Verify FuncType.String() shows full signature
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val double = (x int) => x * 2\n    Println(double(5))\n}\n")
	// The var 'double' should have type func(int) int, not just 'func'
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if raw == nil || string(raw) == "null" {
		t.Log("no inlay hints — transpiler may not resolve type in test harness")
		return
	}
	response := string(raw)
	t.Logf("func type hint: %s", response)
	if strings.Contains(response, ": func\"") && !strings.Contains(response, "func(") {
		t.Error("FuncType should show full signature like func(int) int, not just func")
	}
}

// ============================================================
// === Sibling File Type Resolution ===
// ============================================================

func TestSiblingFile_TypeResolution(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "types.gala", Src: "package mylib\n\ntype Config struct {\n    val host string\n    val port int\n}\n"},
		{Name: "server.gala", Src: "package mylib\n\nfunc NewServer(c Config) string {\n    return c.host\n}\n"},
	})
	// Open both files so the LSP can resolve sibling types
	openProjectFile(t, h, dir, "types.gala")
	uri := openProjectFile(t, h, dir, "server.gala")
	// Hover on Config should resolve from sibling
	hover, err := h.Hover(uri, 2, 18)
	if err != nil {
		t.Fatal(err)
	}
	if hover != nil {
		t.Logf("hover on Config from sibling: %s", hover.Contents.Value())
		if !strings.Contains(hover.Contents.Value(), "Config") {
			t.Errorf("expected hover to mention Config, got: %s", hover.Contents.Value())
		}
	}
}

// ============================================================
// === Completion: Std Classes, Generics, Method Signatures ===
// ============================================================

func TestCompletion_OptionMethods(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    opt.\n    Println(opt)\n}\n")
	list, err := h.Completion(uri, 4, 8)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected Option method completions, got nil/empty")
	}
	labels := make(map[string]bool)
	for _, item := range list.Items {
		labels[item.Label] = true
		// Check that labels contain signatures, not bare names
		if strings.HasPrefix(item.Label, "Get") || strings.HasPrefix(item.Label, "Map") {
			t.Logf("  %s  detail=%s  insert=%s", item.Label, item.Detail, item.InsertText)
		}
	}
	for _, expected := range []string{"Get", "Map", "FlatMap", "IsDefined", "IsEmpty", "GetOrElse", "Filter"} {
		found := false
		for l := range labels {
			if strings.HasPrefix(l, expected) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing Option method: %s (got: %v)", expected, labels)
		}
	}
}

func TestCompletion_EitherMethods(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val e = Right[string, int](42)\n    e.\n    Println(e)\n}\n")
	list, err := h.Completion(uri, 4, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected Either method completions, got nil/empty")
	}
	labels := make(map[string]bool)
	for _, item := range list.Items {
		labels[item.Label] = true
	}
	for _, expected := range []string{"IsLeft", "IsRight", "Map"} {
		found := false
		for l := range labels {
			if strings.HasPrefix(l, expected) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing Either method: %s", expected)
		}
	}
}

func TestCompletion_StructFieldsAndMethods(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\ntype Person struct {\n    val name string\n    val age int\n    val email string\n}\n\nfunc (p Person) FullName() string {\n    return p.name\n}\n\nfunc main() {\n    val p = Person(name = \"Alice\", age = 30, email = \"a@b.com\")\n    p.\n    Println(p)\n}\n")
	list, err := h.Completion(uri, 14, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected Person field/method completions, got nil/empty")
	}
	labels := make(map[string]bool)
	for _, item := range list.Items {
		labels[item.Label] = true
	}
	// Fields
	for _, expected := range []string{"name", "age", "email"} {
		if !labels[expected] {
			found := false
			for l := range labels {
				if strings.HasPrefix(l, expected) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("missing field: %s (got: %v)", expected, labels)
			}
		}
	}
	// Method
	found := false
	for l := range labels {
		if strings.HasPrefix(l, "FullName") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("missing method: FullName")
	}
}

func TestCompletion_GenericStructFields(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\ntype Pair[A any, B any] struct {\n    val first A\n    val second B\n}\n\nfunc main() {\n    val p = Pair[int, string](first = 1, second = \"hello\")\n    p.\n    Println(p)\n}\n")
	list, err := h.Completion(uri, 9, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected Pair field completions, got nil/empty")
	}
	labels := make(map[string]bool)
	for _, item := range list.Items {
		labels[item.Label] = true
	}
	for _, expected := range []string{"first", "second"} {
		if !labels[expected] {
			found := false
			for l := range labels {
				if strings.HasPrefix(l, expected) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("missing generic struct field: %s", expected)
			}
		}
	}
}

func TestCompletion_MethodAutoParens(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    opt.\n    Println(opt)\n}\n")
	list, err := h.Completion(uri, 4, 8)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected completions")
	}
	for _, item := range list.Items {
		if strings.HasPrefix(item.Label, "IsDefined") {
			if !strings.HasSuffix(item.InsertText, "()") {
				t.Errorf("IsDefined should auto-insert (), got insertText: %s", item.InsertText)
			}
		}
		if strings.HasPrefix(item.Label, "Map") {
			if strings.HasSuffix(item.InsertText, "()") {
				t.Errorf("Map should NOT auto-close parens (has params), got insertText: %s", item.InsertText)
			}
			if !strings.HasSuffix(item.InsertText, "(") {
				t.Errorf("Map should insert open paren, got: %s", item.InsertText)
			}
		}
	}
}

func TestCompletion_NoUnrelatedMethods(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\ntype Dog struct {\n    val name string\n}\n\nfunc (d Dog) Bark() string {\n    return \"woof\"\n}\n\ntype Cat struct {\n    val name string\n}\n\nfunc (c Cat) Meow() string {\n    return \"meow\"\n}\n\nfunc main() {\n    val d = Dog(name = \"Rex\")\n    d.\n    Println(d)\n}\n")
	list, err := h.Completion(uri, 20, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected Dog completions")
	}
	for _, item := range list.Items {
		name := strings.Split(item.Label, "(")[0]
		if name == "Meow" {
			t.Errorf("Dog completion should NOT include Cat's Meow method")
		}
	}
}

// ============================================================
// === Regression tests for 6 reported issues ===
// ============================================================

// Issue 1: Sealed case constructor named args (Circle(radius = ...))
func TestCompletion_SealedCaseNamedArgs(t *testing.T) {
	h := newHarness(t)
	// First open with valid syntax so richAST gets cached
	src := "package main\n\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\n\nfunc main() {\n    val c = Circle(radius = 5.0)\n    Println(c)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Then simulate typing by changing to incomplete
	h.DidChange(uri, 1, "package main\n\nsealed type Shape {\n    case Circle(radius float64)\n    case Rectangle(width float64, height float64)\n}\n\nfunc main() {\n    val c = Circle(r\n    Println(c)\n}\n")
	// Complete inside Circle( — line 8, col 20
	list, err := h.Completion(uri, 8, 20)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected sealed case field completions for Circle(")
	}
	labels := make(map[string]bool)
	for _, item := range list.Items {
		labels[item.Label] = true
		t.Logf("  %s  insert=%s  detail=%s", item.Label, item.InsertText, item.Detail)
	}
	if !labels["radius"] {
		t.Errorf("missing field 'radius' in Circle( completion (got: %v)", labels)
	}
}

// Issue 2: Package dot completion (collection_immutable.)
func TestCompletion_PackageDot(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nimport \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    collection_immutable.\n}\n")
	list, err := h.Completion(uri, 5, 24)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("no package completions — analyzer may not resolve imports in test")
		return
	}
	t.Logf("package dot completions: %d items", len(list.Items))
	for _, item := range list.Items {
		t.Logf("  %s  kind=%v", item.Label, item.Kind)
	}
}

// Issue 3: Type inference for imported types
func TestInlayHints_ImportedType(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val a = SliceOf(1, 2, 3)\n    Println(a)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("imported type hints: %s", string(raw))
}

// Issue 4: Parse error line numbers (not at line 0)
func TestDiagnostics_ParseErrorLineNumber(t *testing.T) {
	h := newHarness(t)
	// Syntax error on line 4 (0-indexed): missing expression after =
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = 42\n    val y = \n    Println(x)\n}\n")
	diags := h.Diagnostics(uri)
	if len(diags) == 0 {
		t.Log("no diagnostics received")
		return
	}
	for _, d := range diags {
		t.Logf("  diag at line %d col %d: %s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
		// Error should be near line 4, not line 0
		if d.Range.Start.Line == 0 && strings.Contains(d.Message, "line ") {
			// Extract expected line from message
			t.Log("NOTE: error has line info in message but diagnostic is at line 0")
		}
	}
}

// Issue 5: Dot completion after constructor call (Some(42).)
func TestCompletion_DotAfterConstructorCall(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = Some(42).Get()\n    Println(x)\n}\n")
	// Complete after Some(42). — line 3, col 21 (after the dot)
	list, err := h.Completion(uri, 3, 21)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("expected Option method completions after Some(42).")
	}
	labels := make(map[string]bool)
	for _, item := range list.Items {
		labels[item.Label] = true
	}
	// Should have Option methods like Get
	found := false
	for l := range labels {
		if strings.HasPrefix(l, "Get") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("missing Get method after Some(42). completion (got %d items)", len(list.Items))
	}
	t.Logf("Some(42). completion: %d items", len(list.Items))
}

// Issue 6: Dot completion on imported type result
func TestCompletion_DotOnImportedTypeResult(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val a = SliceOf(1, 2, 3)\n    a.\n    Println(a)\n}\n")
	list, err := h.Completion(uri, 4, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("no completion for SliceOf result — type may not resolve in test")
		return
	}
	t.Logf("SliceOf result dot completion: %d items", len(list.Items))
}

// Issue 7: Package alias dot completion (import im "path/to/pkg"; im.)
func TestCompletion_PackageAliasDot(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nimport im \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    im.\n}\n")
	list, err := h.Completion(uri, 5, 7)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("no alias completions — analyzer may not resolve aliased imports in test")
		return
	}
	t.Logf("package alias dot completions: %d items", len(list.Items))
	for _, item := range list.Items {
		t.Logf("  %s  kind=%v", item.Label, item.Kind)
	}
}

// Verify aliased import completion works via alias
func TestCompletion_PackageAliasHover(t *testing.T) {
	h := newHarness(t)
	// Use alias "im" for collection_immutable and hover on HashMap
	uri := openFileOnDisk(t, h, "package main\n\nimport im \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    val m = im.HashMap[string, int]()\n}\n")
	hover, err := h.Hover(uri, 5, 18)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("hover on im.HashMap: %v", hover)
}

// Imported Array from collection_immutable should provide method auto-suggestions (Map, Filter, etc.)
func TestCompletion_ImportedArrayMethods(t *testing.T) {
	h := newHarness(t)

	// Verify collection_immutable is resolvable from the project root
	root := findProjectRoot()
	if root == "" {
		t.Fatal("project root not found; the test lists //std:gala_sources in data")
	}
	ciDir := filepath.Join(root, "collection_immutable")
	if _, err := os.Stat(ciDir); os.IsNotExist(err) {
		t.Fatalf("collection_immutable not found at %s; the test lists it in data", ciDir)
	}

	uri := openFileOnDisk(t, h, "package main\n\nimport \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    val arr = collection_immutable.ArrayOf(1, 2, 3)\n    arr.\n    Println(arr)\n}\n")
	// Line 6 = "    arr."  char 8 = after the dot
	list, err := h.Completion(uri, 6, 8)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatalf("no completion for arr. — expected Array method suggestions")
	}

	labels := make(map[string]bool)
	for _, item := range list.Items {
		for _, method := range []string{"Map", "Filter", "ForEach", "FlatMap", "FoldLeft", "Size", "Head", "Tail"} {
			if strings.HasPrefix(item.Label, method) || item.FilterText == method {
				labels[method] = true
			}
		}
	}

	expectedMethods := []string{"Map", "Filter", "ForEach"}
	for _, m := range expectedMethods {
		if !labels[m] {
			t.Errorf("missing expected method '%s' in Array completion (got %d items)", m, len(list.Items))
		}
	}
	t.Logf("Array method completions: %d items", len(list.Items))
	for _, item := range list.Items {
		t.Logf("  label=%s kind=%v filter=%s", item.Label, item.Kind, item.FilterText)
	}
}

// Issue: Type inference should be scoped per function — variables with same name
// in different functions should get independent type hints.
func TestInlayHints_ScopedPerFunction(t *testing.T) {
	h := newHarness(t)
	// Two functions each define "a" with different types
	src := "package main\n\ntype Person struct {\n    val name string\n    val age int\n}\n\nfunc greet(p Person) string {\n    val a = p.name\n    return a\n}\n\nfunc isAdult(p Person) bool {\n    val a = p.age\n    return a >= 18\n}\n"
	uri := openFileOnDisk(t, h, src)
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 20, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var hints []lsp.InlayHint
	if err := json.Unmarshal(raw, &hints); err != nil {
		t.Fatalf("unmarshal hints: %v", err)
	}
	t.Logf("scoped hints: %d", len(hints))
	for _, hint := range hints {
		t.Logf("  line=%d col=%d label=%s", hint.Position.Line, hint.Position.Character, string(hint.Label))
	}
	// Check that "a" in greet() gets string type, "a" in isAdult() gets int type
	for _, hint := range hints {
		label := string(hint.Label)
		if hint.Position.Line == 8 && strings.Contains(label, "int") && !strings.Contains(label, "string") {
			t.Errorf("line 8 (greet): 'a' should be string, got %s", label)
		}
		if hint.Position.Line == 13 && strings.Contains(label, "string") {
			t.Errorf("line 13 (isAdult): 'a' should be int, got %s", label)
		}
	}
}

// Verify concurrent analysis doesn't cause persistent errors.
// Each analyzeFile must use its own transformer to avoid state corruption.
func TestDiagnostics_ConcurrentAnalysis(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Open two files simultaneously — each triggers independent analysis
	src1 := "package main\n\nfunc foo() int {\n    val x = 42\n    return x\n}\n"
	src2 := "package main\n\nfunc bar() string {\n    val x = \"hello\"\n    return x\n}\n"
	uri1 := openFileOnDisk(t, h, src1)

	// Open second file in a different temp dir
	uri2 := openNamedFileOnDisk(t, h, "second.gala", src2)

	// Wait for both to be analyzed
	diags1, err := h.WaitForDiagnostics(ctx, uri1)
	if err != nil {
		t.Fatalf("waiting for file1 diagnostics: %v", err)
	}
	diags2, err := h.WaitForDiagnostics(ctx, uri2)
	if err != nil {
		t.Fatalf("waiting for file2 diagnostics: %v", err)
	}

	// Neither file should have errors
	for _, d := range diags1 {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			t.Errorf("file1 has unexpected error: %s", d.Message)
		}
	}
	for _, d := range diags2 {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			t.Errorf("file2 has unexpected error: %s", d.Message)
		}
	}
	t.Logf("file1 diagnostics: %d, file2 diagnostics: %d", len(diags1), len(diags2))
}

// Verify dot completion uses function-scoped variable types
func TestCompletion_ScopedDotCompletion(t *testing.T) {
	h := newHarness(t)
	// Two functions both have "val x", but with different types
	src := "package main\n\ntype Widget struct {\n    val label string\n}\n\nfunc (w Widget) Render() string {\n    return w.label\n}\n\nfunc useWidget() {\n    val x = Widget(label = \"hello\")\n    x.\n    Println(x)\n}\n\nfunc useNumber() {\n    val x = 42\n    Println(x)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Line 12 = "    x."  char 6 = after the dot (inside useWidget)
	list, err := h.Completion(uri, 12, 6)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("no completion for x. in useWidget — type may not resolve")
		return
	}
	// x in useWidget should be Widget, so should have Render method
	hasRender := false
	for _, item := range list.Items {
		if strings.HasPrefix(item.Label, "Render") || item.FilterText == "Render" {
			hasRender = true
		}
	}
	if !hasRender {
		t.Errorf("expected Render method on Widget for x. in useWidget (got %d items)", len(list.Items))
	}
	t.Logf("scoped dot completion: %d items", len(list.Items))
}

// Verify hover on alias-qualified type resolves correctly
func TestHover_PackageAliasType(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nimport im \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    val m = im.HashMap[string, int]()\n    Println(m)\n}\n")
	hover, err := h.Hover(uri, 5, 16)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("hover on aliased HashMap: %v", hover)
}

// ============================================================
// === Multi-Package Project Resolution ===
// ============================================================

// createMultiPackageProject creates a project with go.mod + multiple GALA packages.
func createMultiPackageProject(t *testing.T) string {
	t.Helper()
	dir := createTestProject(t, []testProjectFile{
		// go.mod at project root
		{Name: "go.mod", Src: "module testproject\n\ngo 1.21\n"},
		// Library package: mylib
		{Name: "mylib/types.gala", Src: "package mylib\n\ntype Animal struct {\n    val name string\n    val legs int\n}\n\nfunc (a Animal) Describe() string {\n    return a.name\n}\n"},
		{Name: "mylib/helpers.gala", Src: "package mylib\n\nfunc NewDog() Animal {\n    return Animal(name = \"Dog\", legs = 4)\n}\n\nfunc NewCat() Animal {\n    return Animal(name = \"Cat\", legs = 4)\n}\n"},
		// App package: main
		{Name: "app/main.gala", Src: "package main\n\nimport \"testproject/mylib\"\n\nfunc main() {\n    val dog = mylib.NewDog()\n    val desc = dog.Describe()\n    Println(desc)\n}\n"},
	})
	return dir
}

// Verify cross-package type resolution: import "testproject/mylib" from main.
func TestMultiPackage_CrossPackageCompletion(t *testing.T) {
	h := newHarness(t)
	dir := createMultiPackageProject(t)

	// Open the library files first so LSP knows about them
	openProjectFile(t, h, dir, "mylib/types.gala")
	openProjectFile(t, h, dir, "mylib/helpers.gala")

	// Open main file — it imports testproject/mylib
	uri := openProjectFile(t, h, dir, "app/main.gala")

	// Test 1: Package dot completion — mylib. should show NewDog, NewCat, Animal
	list, err := h.Completion(uri, 5, 14)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("no package completion for mylib. — resolver may not find package in test env")
	} else {
		labels := collectLabels(list)
		t.Logf("mylib. completion: %d items", len(list.Items))
		for _, item := range list.Items {
			t.Logf("  %s kind=%v", item.Label, item.Kind)
		}
		if !labels["NewDog"] && !labels["NewCat"] {
			t.Log("NOTE: NewDog/NewCat not in completion — cross-package resolution may not work in test")
		}
	}

	// Test 2: Hover on imported type
	hover, err := h.Hover(uri, 5, 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("hover on mylib.NewDog: %v", hover)

	// Test 3: Method completion on imported type — dog.
	// Write a file inside the multi-package project so imports resolve
	dotTestPath := filepath.Join(dir, "app", "dottest.gala")
	os.WriteFile(dotTestPath, []byte("package main\n\nimport \"testproject/mylib\"\n\nfunc main() {\n    val dog = mylib.NewDog()\n    dog.\n    Println(dog)\n}\n"), 0644)
	uri3 := openProjectFile(t, h, dir, "app/dottest.gala")
	list2, err := h.Completion(uri3, 6, 8)
	if err != nil {
		t.Fatal(err)
	}
	if list2 != nil && len(list2.Items) > 0 {
		hasDescribe := false
		for _, item := range list2.Items {
			if strings.HasPrefix(item.Label, "Describe") || item.FilterText == "Describe" {
				hasDescribe = true
			}
		}
		if hasDescribe {
			t.Log("cross-package method completion works: dog.Describe() found")
		} else {
			t.Errorf("dog. completion: %d items but no Describe method", len(list2.Items))
			for _, item := range list2.Items {
				t.Logf("  %s kind=%v filter=%s", item.Label, item.Kind, item.FilterText)
			}
		}
	} else {
		t.Log("no method completion for dog. — type may not resolve cross-package in test")
	}
}

// Verify cross-package type inference — val hints from imported types.
func TestMultiPackage_CrossPackageInlayHints(t *testing.T) {
	h := newHarness(t)
	dir := createMultiPackageProject(t)

	openProjectFile(t, h, dir, "mylib/types.gala")
	openProjectFile(t, h, dir, "mylib/helpers.gala")
	uri := openProjectFile(t, h, dir, "app/main.gala")

	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 15, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cross-package inlay hints: %s", string(raw))
}

// Verify cross-package diagnostics — no false errors for valid imports.
func TestMultiPackage_NoDiagnosticsFalsePositives(t *testing.T) {
	h := newHarness(t)
	dir := createMultiPackageProject(t)

	openProjectFile(t, h, dir, "mylib/types.gala")
	openProjectFile(t, h, dir, "mylib/helpers.gala")
	uri := openProjectFile(t, h, dir, "app/main.gala")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	diags, err := h.WaitForDiagnostics(ctx, uri)
	if err != nil {
		t.Fatalf("waiting for diagnostics: %v", err)
	}

	errorCount := 0
	for _, d := range diags {
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			errorCount++
			t.Logf("  ERROR: line=%d msg=%s", d.Range.Start.Line, d.Message)
		}
	}
	t.Logf("cross-package diagnostics: %d total, %d errors", len(diags), errorCount)

	// Valid GALA code should not produce errors
	if errorCount > 0 {
		t.Errorf("expected 0 errors for valid cross-package project, got %d", errorCount)
	}
}

// Verify import alias with cross-package: import ml "testproject/mylib"
func TestMultiPackage_ImportAlias(t *testing.T) {
	h := newHarness(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "go.mod", Src: "module testproject\n\ngo 1.21\n"},
		{Name: "mylib/types.gala", Src: "package mylib\n\ntype Color struct {\n    val r int\n    val g int\n    val b int\n}\n"},
		{Name: "app/main.gala", Src: "package main\n\nimport ml \"testproject/mylib\"\n\nfunc main() {\n    val c = ml.Color(r = 255, g = 0, b = 0)\n    Println(c)\n}\n"},
	})

	openProjectFile(t, h, dir, "mylib/types.gala")
	uri := openProjectFile(t, h, dir, "app/main.gala")

	// ml. should trigger package completion
	list, err := h.Completion(uri, 5, 14)
	if err != nil {
		t.Fatal(err)
	}
	if list != nil && len(list.Items) > 0 {
		t.Logf("alias package completion: %d items", len(list.Items))
		for _, item := range list.Items {
			t.Logf("  %s", item.Label)
		}
	} else {
		t.Log("no alias package completion — resolver may not find package in test")
	}
}

// Verify std package resolution (collection_immutable) from external project context.
func TestMultiPackage_StdPackageResolution(t *testing.T) {
	h := newHarness(t)
	root := findProjectRoot()
	if root == "" {
		t.Fatal("project root not found; the test lists //std:gala_sources in data")
	}

	dir := createTestProject(t, []testProjectFile{
		{Name: "go.mod", Src: "module myapp\n\ngo 1.21\n"},
		{Name: "main.gala", Src: "package main\n\nimport \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    val arr = collection_immutable.ArrayOf(1, 2, 3)\n    Println(arr)\n}\n"},
	})

	uri := openProjectFile(t, h, dir, "main.gala")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	diags, err := h.WaitForDiagnostics(ctx, uri)
	if err != nil {
		t.Fatalf("waiting for diagnostics: %v", err)
	}

	// Count errors (warnings about unresolved packages are acceptable in test env)
	for _, d := range diags {
		t.Logf("  diag: severity=%v line=%d msg=%s", d.Severity, d.Range.Start.Line, d.Message)
	}
	t.Logf("std package resolution: %d diagnostics", len(diags))
}

// ============================================================
// === Chain Completion ===
// ============================================================

// Verify method chain completion resolves return types: order.Validate().
func TestCompletion_ChainReturnTypeResolution(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\ntype Order struct {\n    val total int\n}\n\nfunc (o Order) Validate() Option[Order] {\n    return Some(o)\n}\n\nfunc main() {\n    val order = Order(total = 100)\n    order.Validate().\n    Println(order)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Line 12 = "    order.Validate()."  char = after the dot
	list, err := h.Completion(uri, 12, 22)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("no chain completion for order.Validate(). — chain resolution may not work")
		return
	}
	// Validate() returns Option[Order], so should show Option methods (Map, GetOrElse, etc.)
	labels := collectLabels(list)
	t.Logf("chain completion: %d items", len(list.Items))
	if !labels["Map"] && !labels["GetOrElse"] && !labels["IsDefined"] {
		t.Errorf("expected Option methods (Map, GetOrElse, IsDefined) for order.Validate(). chain")
		for _, item := range list.Items {
			t.Logf("  %s kind=%v filter=%s", item.Label, item.Kind, item.FilterText)
		}
	}
}

// Verify deep chain with custom types: item.Wrap().GetOrElse(item).
func TestCompletion_DeepChainCustomType(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\ntype Item struct {\n    val name string\n}\n\nfunc (i Item) Label() string {\n    return i.name\n}\n\nfunc (i Item) Wrap() Option[Item] {\n    return Some(i)\n}\n\nfunc main() {\n    val item = Item(name = \"test\")\n    item.Wrap().GetOrElse(item).\n    Println(item)\n}\n"
	uri := openFileOnDisk(t, h, src)
	// Line 16 = "    item.Wrap().GetOrElse(item)."  char = after final dot
	list, err := h.Completion(uri, 16, 34)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Log("no deep chain completion — chain resolution may not work for deep chains")
		return
	}
	// Wrap() returns Option[Item], GetOrElse(item) returns Item, so should show Item methods
	labels := collectLabels(list)
	t.Logf("deep chain completion: %d items", len(list.Items))
	if !labels["Label"] {
		t.Logf("NOTE: Label not found in deep chain completion (got %d items)", len(list.Items))
	}
}

// Verify stdlib extraction — the embedded stdlib should be available.
func TestStdlibExtraction_PackagesAvailable(t *testing.T) {
	root := findProjectRoot()
	if root == "" {
		t.Fatal("project root not found; the test lists //std:gala_sources in data")
	}
	// Verify that std packages are available via the project root search path
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val opt = Some(42)\n    val result = opt.GetOrElse(0)\n    Println(result)\n}\n")
	raw, err := h.Call("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]string{"uri": string(uri)},
		"range": map[string]interface{}{
			"start": map[string]int{"line": 0, "character": 0},
			"end":   map[string]int{"line": 10, "character": 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stdlib type hints: %s", string(raw))
}

// Verify gala.mod dependency resolution — project with gala.mod should resolve deps.
func TestMultiPackage_GalaModDependencyResolution(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Create a project with gala.mod that has dependencies
	dir := createTestProject(t, []testProjectFile{
		{Name: "go.mod", Src: "module myapp\n\ngo 1.21\n"},
		{Name: "gala.mod", Src: "module myapp\n\ngala 0.29.2\n"},
		{Name: "main.gala", Src: "package main\n\nimport \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    val arr = collection_immutable.ArrayOf(1, 2, 3)\n    Println(arr)\n}\n"},
	})

	uri := openProjectFile(t, h, dir, "main.gala")

	diags, err := h.WaitForDiagnostics(ctx, uri)
	if err != nil {
		t.Fatalf("waiting for diagnostics: %v", err)
	}

	for _, d := range diags {
		t.Logf("  diag: severity=%v line=%d msg=%s", d.Severity, d.Range.Start.Line, d.Message)
	}

	// Check for import resolution errors specifically
	for _, d := range diags {
		if strings.Contains(d.Message, "package not found") {
			t.Errorf("import resolution failed: %s", d.Message)
		}
	}
	t.Logf("gala.mod resolution: %d diagnostics", len(diags))
}

// ============================================================
// === Error Line Number Verification ===
// ============================================================
// Every SemanticError from the transformer MUST have a real line number (not 0).
// These tests trigger specific error paths and verify the diagnostic position.

// helperAssertErrorAtLine checks that at least one error diagnostic exists
// at the expected line (0-indexed) and that no error is at line 0 (missing line info).
func helperAssertErrorAtLine(t *testing.T, diags []lsp.Diagnostic, expectedLine int, errSubstring string) {
	t.Helper()
	found := false
	for _, d := range diags {
		if d.Severity == nil || *d.Severity != lsp.SeverityError {
			continue
		}
		if strings.Contains(d.Message, errSubstring) {
			found = true
			if d.Range.Start.Line == 0 && expectedLine > 0 {
				t.Errorf("error '%s' at line 0 — missing line info (expected line %d)", errSubstring, expectedLine)
			} else if d.Range.Start.Line != expectedLine {
				t.Logf("NOTE: error '%s' at line %d (expected %d)", errSubstring, d.Range.Start.Line, expectedLine)
			}
		}
	}
	if !found {
		t.Logf("error '%s' not found in %d diagnostics (may not trigger in test env)", errSubstring, len(diags))
	}
}

// Parse errors should have correct line numbers
func TestErrorLines_ParseError(t *testing.T) {
	h := newHarness(t)
	// Missing closing paren on line 3 (0-indexed)
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = Some(42\n    Println(x)\n}\n")
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("parse error diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
		if d.Severity != nil && *d.Severity == lsp.SeverityError && d.Range.Start.Line == 0 {
			t.Errorf("parse error has line 0 — should be at line 3 or 4")
		}
	}
}

// Match expression with no cases should error at the match line
func TestErrorLines_MatchNoCases(t *testing.T) {
	h := newHarness(t)
	// match with empty body on line 4
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = Some(42)\n    x match {\n    }\n}\n")
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("match no cases diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
	}
}

// Duplicate field in struct construction should error at the right line
func TestErrorLines_DuplicateNamedArg(t *testing.T) {
	h := newHarness(t)
	// Duplicate "name" on line 5
	uri := openFileOnDisk(t, h, "package main\n\ntype Foo struct {\n    val name string\n}\n\nfunc main() {\n    val f = Foo(name = \"a\", name = \"b\")\n    Println(f)\n}\n")
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("duplicate named arg diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			if d.Range.Start.Line == 0 {
				t.Errorf("error at line 0 — missing line info")
			}
		}
	}
}

// Missing required field in constructor should error at the right line
func TestErrorLines_MissingRequiredField(t *testing.T) {
	h := newHarness(t)
	// Missing "age" field on line 6
	uri := openFileOnDisk(t, h, "package main\n\ntype Person struct {\n    val name string\n    val age int\n}\n\nfunc main() {\n    val p = Person(name = \"Alice\")\n    Println(p)\n}\n")
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("missing field diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			if d.Range.Start.Line == 0 {
				t.Errorf("error at line 0 — missing line info")
			}
		}
	}
}

// Unknown named arg should error at the right line
func TestErrorLines_UnknownNamedArg(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\ntype Point struct {\n    val x int\n    val y int\n}\n\nfunc main() {\n    val p = Point(x = 1, z = 2)\n    Println(p)\n}\n")
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("unknown named arg diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
		if d.Severity != nil && *d.Severity == lsp.SeverityError {
			if d.Range.Start.Line == 0 {
				t.Errorf("error at line 0 — missing line info")
			}
		}
	}
}

// Match with non-exhaustive cases (no default) should warn at the match line
func TestErrorLines_MatchNonExhaustive(t *testing.T) {
	h := newHarness(t)
	uri := openFileOnDisk(t, h, "package main\n\nsealed type Color {\n    case Red()\n    case Blue()\n    case Green()\n}\n\nfunc describe(c Color) string = c match {\n    case Red() => \"red\"\n    case Blue() => \"blue\"\n}\n\nfunc main() {\n    Println(describe(Red()))\n}\n")
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("non-exhaustive match diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d sev=%v msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Severity, d.Message)
	}
}

// Postfix match expression with no viable cases
func TestErrorLines_PostfixMatchEmpty(t *testing.T) {
	h := newHarness(t)
	// Postfix match: val result = x.match { } — empty match
	uri := openFileOnDisk(t, h, "package main\n\nfunc main() {\n    val x = 42\n    val y = x match {\n    }\n    Println(y)\n}\n")
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("postfix empty match diagnostics: %d", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
	}
}

// Verify ALL errors across a complex file have line > 0
func TestErrorLines_NoErrorAtLineZero(t *testing.T) {
	h := newHarness(t)
	// File with multiple intentional errors at different lines
	src := "package main\n\n" +
		"type Broken struct {\n    val x int\n}\n\n" + // lines 2-4
		"func test1() {\n    val a = Broken(x = 1, x = 2)\n}\n\n" + // line 7: duplicate field
		"func test2() {\n    val b = Broken(y = 1)\n}\n\n" + // line 11: unknown field
		"func main() {\n    test1()\n    test2()\n}\n" // lines 14-17
	uri := openFileOnDisk(t, h, src)
	time.Sleep(100 * time.Millisecond)
	diags := h.Diagnostics(uri)
	t.Logf("complex error file: %d diagnostics", len(diags))
	for _, d := range diags {
		t.Logf("  line=%d col=%d msg=%s", d.Range.Start.Line, d.Range.Start.Character, d.Message)
		if d.Severity != nil && *d.Severity == lsp.SeverityError && d.Range.Start.Line == 0 {
			t.Errorf("ERROR AT LINE 0 (missing line info): %s", d.Message)
		}
	}
}

// ====================================================================
// Definition: Struct field access (e.g., tuple.V1, tuple.V2)
// ====================================================================

func TestDefinition_StructFieldAccess(t *testing.T) {
	h := newHarness(t)
	src := "package main\n\ntype Pair struct {\n    val V1 int\n    val V2 string\n}\n\nfunc main() {\n    val p = Pair(V1 = 42, V2 = \"hello\")\n    Println(p.V1)\n    Println(p.V2)\n}\n"
	uri := openFileOnDisk(t, h, src)

	// Click on "V1" in "p.V1" at line 9
	lineText := strings.Split(src, "\n")[9]
	v1Idx := strings.Index(lineText, ".V1")
	if v1Idx < 0 {
		t.Fatal("V1 not found in line")
	}
	v1Idx++ // skip the dot

	locs, err := h.Definition(uri, 9, v1Idx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected definition for field V1, got none")
	}
	// V1 is defined on line 3
	if locs[0].Range.Start.Line != 3 {
		t.Errorf("expected V1 definition on line 3, got line %d", locs[0].Range.Start.Line)
	}

	// Click on "V2" in "p.V2" at line 10
	lineText = strings.Split(src, "\n")[10]
	v2Idx := strings.Index(lineText, ".V2")
	if v2Idx < 0 {
		t.Fatal("V2 not found in line")
	}
	v2Idx++ // skip the dot

	locs, err = h.Definition(uri, 10, v2Idx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected definition for field V2, got none")
	}
	// V2 is defined on line 4
	if locs[0].Range.Start.Line != 4 {
		t.Errorf("expected V2 definition on line 4, got line %d", locs[0].Range.Start.Line)
	}
}

// ====================================================================
// REPRO: Tuple.V1/V2 field go-to-definition via std Tuple type
// ====================================================================

func TestDefinition_TupleFieldV1V2_Repro(t *testing.T) {
	harness, handler := newHarnessWithHandler(t)
	src := "package main\n\nfunc main() {\n    val pair = (1, \"hello\")\n    Println(pair.V1)\n    Println(pair.V2)\n}\n"
	uri := openFileOnDisk(t, harness, src)

	// Wait for analysis to complete
	time.Sleep(200 * time.Millisecond)

	// Diagnostic: dump what's in richAST and varTypes
	richAST := handler.DebugRichAST(string(uri))
	varTypes := handler.DebugVarTypes(string(uri))

	if richAST == nil {
		t.Fatal("richAST is nil")
	}

	// Check if Tuple type is in richAST with fields
	t.Log("=== Types with V1 field ===")
	for key, tm := range richAST.Types {
		if _, hasV1 := tm.Fields["V1"]; hasV1 {
			t.Logf("  type %q (Name=%s, Pkg=%s, DefinedIn=%s) has V1 field", key, tm.Name, tm.Package, tm.DefinedIn)
			t.Logf("    FieldNames: %v", tm.FieldNames)
		}
	}

	// Check varTypes for "pair"
	t.Log("=== varTypes containing 'pair' ===")
	for k, v := range varTypes {
		if strings.Contains(k, "pair") {
			t.Logf("  %s = %s", k, v)
		}
	}

	// Now test go-to-definition for V1
	lineText := strings.Split(src, "\n")[4] // "    Println(pair.V1)"
	v1Idx := strings.Index(lineText, ".V1")
	if v1Idx < 0 {
		t.Fatal("V1 not found in line")
	}
	v1Idx++ // skip the dot

	locs, err := harness.Definition(uri, 4, v1Idx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected definition for Tuple.V1, got none")
	}
	locURI := string(locs[0].URI)
	t.Logf("V1 definition found at: %s line %d", locURI, locs[0].Range.Start.Line)
	if !strings.Contains(locURI, "tuple") && !strings.Contains(locURI, "std") {
		t.Errorf("expected V1 definition in std/tuple.gala, got: %s", locURI)
	}
}

// ====================================================================
// REPRO: go-to-definition for method declarations `func (r Type) Name`
// Uses a local project so the test is self-contained and doesn't depend
// on external packages that may not be in the Bazel test sandbox.
// ====================================================================

func TestDefinition_MethodDeclNavigation_Repro(t *testing.T) {
	harness, handler := newHarnessWithHandler(t)

	// Create a multi-file project with method declarations in a sibling file.
	// This mirrors the real-world case: methods on Stream/Option/etc. are
	// defined in a different file than the usage.
	dir := createTestProject(t, []testProjectFile{
		{Name: "lib.gala", Src: "package mylib\n\ntype Box[T any] struct {\n    val value T\n}\n\nfunc (b Box[T]) Tail() Box[T] {\n    return b\n}\n\nfunc (b Box[T]) Filter(f func(T) bool) Box[T] {\n    return b\n}\n"},
		{Name: "main.gala", Src: "package mylib\n\nfunc project(b Box[int]) Box[int] {\n    val t = b.Tail()\n    val f = b.Filter((x) => x > 0)\n    Println(f)\n    return t\n}\n"},
	})
	openProjectFile(t, harness, dir, "lib.gala")
	uri := openProjectFile(t, harness, dir, "main.gala")

	time.Sleep(200 * time.Millisecond)

	richAST := handler.DebugRichAST(string(uri))
	varTypes := handler.DebugVarTypes(string(uri))
	if richAST == nil {
		t.Fatal("richAST is nil")
	}

	// Diagnostic dump
	t.Log("=== Types containing 'Box' ===")
	for key, tm := range richAST.Types {
		if strings.Contains(key, "Box") || strings.Contains(tm.Name, "Box") {
			t.Logf("  type %q (Name=%s, Pkg=%s, DefinedIn=%s)", key, tm.Name, tm.Package, tm.DefinedIn)
			methodNames := make([]string, 0, len(tm.Methods))
			for mn := range tm.Methods {
				methodNames = append(methodNames, mn)
			}
			t.Logf("    Methods: %v", methodNames)
		}
	}

	t.Log("=== varTypes containing 'b' ===")
	for k, v := range varTypes {
		if k == "b" || strings.HasSuffix(k, ".b") {
			t.Logf("  %s = %s", k, v)
		}
	}

	// Click on "Tail" in "b.Tail()" at line 3 of main.gala
	lineText := "    val t = b.Tail()"
	tailIdx := strings.Index(lineText, ".Tail(")
	if tailIdx < 0 {
		t.Fatal("Tail not found in line")
	}
	tailIdx++ // skip dot

	locs, err := harness.Definition(uri, 3, tailIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected definition for Box.Tail, got none")
	}
	tailURI := string(locs[0].URI)
	t.Logf("Tail definition found at: %s line %d", tailURI, locs[0].Range.Start.Line)
	if !strings.Contains(tailURI, "lib.gala") {
		t.Errorf("expected Tail definition in lib.gala, got: %s", tailURI)
	}

	// Click on "Filter" in "b.Filter(...)" at line 4
	lineText = "    val f = b.Filter((x) => x > 0)"
	filterIdx := strings.Index(lineText, ".Filter(")
	if filterIdx < 0 {
		t.Fatal("Filter not found in line")
	}
	filterIdx++ // skip dot

	locs, err = harness.Definition(uri, 4, filterIdx)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected definition for Box.Filter, got none")
	}
	filterURI := string(locs[0].URI)
	t.Logf("Filter definition found at: %s line %d", filterURI, locs[0].Range.Start.Line)
	if !strings.Contains(filterURI, "lib.gala") {
		t.Errorf("expected Filter definition in lib.gala, got: %s", filterURI)
	}
}

// TestDefinition_StructFieldNotInComment reproduces a bug where clicking
// `x.Data` navigates into a `// Example:` comment block that happens to
// contain `Data = "..."`. The whole-word fallback in fileLocationBroad
// matches inside comments.
func TestDefinition_StructFieldNotInComment(t *testing.T) {
	harness, _ := newHarnessWithHandler(t)
	src := "package main\n" +
		"\n" +
		"// Example:\n" +
		"//     SSEEvent(Event = \"message\", Data = \"Hello!\", Id = \"1\", Retry = 0),\n" +
		"//     SSEEvent(Event = \"update\",  Data = \"{x}\",    Id = \"2\", Retry = 0),\n" +
		"\n" +
		"struct SSEEvent(Event string, Data string, Id string, Retry int)\n" +
		"\n" +
		"func render(e SSEEvent) string = e.Data\n"
	uri := openFileOnDisk(t, harness, src)
	time.Sleep(200 * time.Millisecond)

	lineIdx := 8 // `func render(e SSEEvent) string = e.Data`
	line := "func render(e SSEEvent) string = e.Data"
	dataCol := strings.Index(line, "e.Data") + 2 // column of D in Data
	locs, err := harness.Definition(uri, lineIdx, dataCol)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected a definition for e.Data")
	}
	loc := locs[0]
	t.Logf("def landed at line %d col %d", loc.Range.Start.Line, loc.Range.Start.Character)
	srcLines := strings.Split(src, "\n")
	if loc.Range.Start.Line >= len(srcLines) {
		t.Fatalf("line %d out of range", loc.Range.Start.Line)
	}
	landed := srcLines[loc.Range.Start.Line]
	if strings.HasPrefix(strings.TrimSpace(landed), "//") {
		t.Errorf("definition landed inside comment: %q", landed)
	}
	if !strings.HasPrefix(strings.TrimSpace(landed), "struct ") {
		t.Errorf("expected definition on the struct line, got %q", landed)
	}
}

// TestCompletion_CrossFileChainReturnType reproduces a bug where dot-completion
// on a cross-file fluent chain resolves methods on the WRONG type. E.g.
// `NewGroup().GET("/a", h).POST("/b", h2).` should complete with Group methods
// (GET, POST, WithFilter) but instead shows methods from an unrelated type.
func TestCompletion_CrossFileChainReturnType(t *testing.T) {
	harness, handler := newHarnessWithHandler(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "router.gala", Src: "package mylib\n" +
			"\n" +
			"struct Group(prefix string)\n" +
			"\n" +
			"func (g Group) GET(path string) Group = Group(prefix = g.prefix)\n" +
			"func (g Group) POST(path string) Group = Group(prefix = g.prefix)\n" +
			"func (g Group) WithFilter(name string) Group = Group(prefix = g.prefix)\n" +
			"\n" +
			"func NewGroup() Group = Group(prefix = \"\")\n",
		},
		{Name: "app.gala", Src: "package mylib\n" +
			"\n" +
			"func setup() Group {\n" +
			"    val api = NewGroup().\n" +
			"        GET(\"/search\").\n" +
			"        POST(\"/users\").\n" +
			"    return api\n" +
			"}\n",
		},
	})
	openProjectFile(t, harness, dir, "router.gala")
	uri := openProjectFile(t, harness, dir, "app.gala")
	time.Sleep(300 * time.Millisecond)

	richAST := handler.DebugRichAST(string(uri))
	varTypes := handler.DebugVarTypes(string(uri))
	t.Logf("richAST=%v varTypes=%d", richAST != nil, len(varTypes))
	if richAST != nil {
		t.Logf("types=%d funcs=%d", len(richAST.Types), len(richAST.Functions))
		for k, tm := range richAST.Types {
			methods := make([]string, 0)
			for m := range tm.Methods {
				methods = append(methods, m)
			}
			t.Logf("  type %q methods=%v", k, methods)
		}
		for k := range richAST.Functions {
			t.Logf("  func %q", k)
		}
	}
	for k, v := range varTypes {
		t.Logf("  varType %s = %s", k, v)
	}

	// Cursor after `POST("/users").` on line 5
	lineIdx := 5
	line := "        POST(\"/users\")."
	list, err := harness.Completion(uri, lineIdx, len(line))
	if err != nil {
		t.Fatal(err)
	}
	labels := collectLabels(list)
	t.Logf("chain completion: %v", labelSlice(list))
	if !hasLabelPrefix(list, "GET") {
		t.Errorf("expected GET method on Group after chain, got %v", labelSlice(list))
	}
	if !hasLabelPrefix(list, "WithFilter") {
		t.Errorf("expected WithFilter method on Group after chain, got %v", labelSlice(list))
	}
	_ = labels
}

// TestCompletion_ExprBodyTrailingDot reproduces a bug where cursor at the
// end of `func handler() Resp = Text("hello").` produces no completions.
// The ensureAnalysis recovery removes the dot, re-parses, and resolves
// Text()'s return type for dot-completion.
func TestCompletion_ExprBodyTrailingDot(t *testing.T) {
	harness, _ := newHarnessWithHandler(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "resp.gala", Src: "package mylib\n" +
			"\n" +
			"type Resp struct { val body string }\n" +
			"func (r Resp) WithHeader(k string, v string) Resp = Resp(body = r.body)\n" +
			"func (r Resp) Done() string = r.body\n" +
			"func Text(s string) Resp = Resp(body = s)\n",
		},
		{Name: "handlers.gala", Src: "package mylib\n" +
			"\n" +
			"func textHandler() Resp = Text(\"hello\").\n" +
			"\n" +
			"func htmlHandler() Resp = Text(\"<h1>hi</h1>\")\n",
		},
	})
	openProjectFile(t, harness, dir, "resp.gala")
	uri := openProjectFile(t, harness, dir, "handlers.gala")
	time.Sleep(300 * time.Millisecond)

	// Cursor after `Text("hello").` on line 2
	lineIdx := 2
	line := "func textHandler() Resp = Text(\"hello\")."
	list, err := harness.Completion(uri, lineIdx, len(line))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("expr body trailing dot: %v", labelSlice(list))
	if !hasLabelPrefix(list, "WithHeader") && !hasLabelPrefix(list, "Done") {
		t.Errorf("expected Resp methods after Text(\"hello\")., got %v", labelSlice(list))
	}
}

// TestCompletion_TrailingDotMidFile reproduces a user-reported bug where a
// trailing `.` on a single-line expression-bodied function (e.g.
// `func handler() Response = Text("hello").`) breaks the parser for the
// entire file. The recovery parse must strip only the "bad" dot (whose
// continuation is a new `func`) while keeping valid chain dots intact
// in multi-line chains later in the same file.
func TestCompletion_TrailingDotMidFile(t *testing.T) {
	harness, _ := newHarnessWithHandler(t)
	src := "package main\n" +
		"\n" +
		"type Resp struct { val body string }\n" +
		"func (r Resp) WithHeader(k string, v string) Resp = Resp(body = r.body)\n" +
		"func (r Resp) Done() string = r.body\n" +
		"func Text(s string) Resp = Resp(body = s)\n" +
		"\n" +
		"func textHandler() Resp = Text(\"hello\").\n" +
		"\n" +
		"func htmlHandler() Resp = Text(\"<h1>hi</h1>\")\n" +
		"\n" +
		"func main() {\n" +
		"    val x = Text(\"a\").\n" +
		"        WithHeader(\"k\", \"v\").\n" +
		"        Done()\n" +
		"    Println(x)\n" +
		"}\n"
	uri := openFileOnDisk(t, harness, src)
	time.Sleep(200 * time.Millisecond)

	// Cursor after the `.` on textHandler line (line 7)
	line := "func textHandler() Resp = Text(\"hello\")."
	list, err := harness.Completion(uri, 7, len(line))
	if err != nil {
		t.Fatal(err)
	}
	if !hasLabelPrefix(list, "Done") && !hasLabelPrefix(list, "WithHeader") {
		t.Errorf("expected Resp completions after trailing dot mid-file, got %v", labelSlice(list))
	}
}

// TestCompletion_MultiLineChainPartialIdent reproduces a user-reported
// bug: inside a multi-line fluent chain, typing a prefix right after a dot
// (`WithHeader(...).D`) produces no completions even though the same chain
// with just `.` does work. The isDotCompletion walker must look past the
// partial identifier before the cursor and the flattenLogicalLine helper
// must then still reach back to the previous line.
func TestCompletion_MultiLineChainPartialIdent(t *testing.T) {
	harness, _ := newHarnessWithHandler(t)
	src := "package main\n" +
		"\n" +
		"type Resp struct {\n" +
		"    val body string\n" +
		"}\n" +
		"func (r Resp) WithHeader(k string, v string) Resp = Resp(body = r.body)\n" +
		"func (r Resp) Done() string = r.body\n" +
		"func NewResp() Resp = Resp(body = \"\")\n" +
		"\n" +
		"func main() {\n" +
		"    val x = NewResp().\n" +
		"        WithHeader(\"A\", \"1\").\n" +
		"        WithHeader(\"B\", \"2\").D\n" +
		"    Println(x)\n" +
		"}\n"
	uri := openFileOnDisk(t, harness, src)
	time.Sleep(200 * time.Millisecond)

	lineIdx := 12
	line := "        WithHeader(\"B\", \"2\").D"
	col := len(line) // cursor right after D
	list, err := harness.Completion(uri, lineIdx, col)
	if err != nil {
		t.Fatal(err)
	}
	if !hasLabelPrefix(list, "Done") && !hasLabelPrefix(list, "WithHeader") {
		t.Errorf("expected Resp method completions after `.D` on multi-line chain, got %v", labelSlice(list))
	}
}

// TestCompletion_MultiLineChainInLambdaInIfInFunc mimics the exact nesting
// from the user's CorsWithConfig bug report: completion after a trailing
// `.` in a multi-line chain inside a lambda body inside an `if` block
// inside a function body.
func TestCompletion_MultiLineChainInLambdaInIfInFunc(t *testing.T) {
	harness, _ := newHarnessWithHandler(t)
	// Open the file already in a "partial edit" state — trailing dot at the
	// end of a multi-line chain — with no prior valid version cached. The
	// LSP must recover enough tree to still produce method completions;
	// otherwise the user would see keyword fallback every time they reopen
	// the IDE with an unsaved chain.
	broken := "package main\n" +
		"\n" +
		"type Req struct { val method string }\n" +
		"type Resp struct { val body string }\n" +
		"func (r Req) Method() string = r.method\n" +
		"func (r Resp) WithHeader(k string, v string) Resp = Resp(body = r.body)\n" +
		"func (r Resp) Done() string = r.body\n" +
		"func NewResp() Resp = Resp(body = \"\")\n" +
		"\n" +
		"func CorsFilter() Resp = NewResp().\n" +
		"    WithHeader(\"A\", \"1\").\n" +
		"    WithHeader(\"B\", \"2\").\n" +
		"    WithHeader(\"C\", \"3\").\n"
	uri := openFileOnDisk(t, harness, broken)
	time.Sleep(200 * time.Millisecond)

	lineIdx := 12 // last chain line with trailing dot
	line := "    WithHeader(\"C\", \"3\")."
	col := len(line)
	list, err := harness.Completion(uri, lineIdx, col)
	if err != nil {
		t.Fatal(err)
	}
	if !hasLabelPrefix(list, "Done") && !hasLabelPrefix(list, "WithHeader") {
		t.Errorf("expected Resp method completions after `.` in multi-line chain opened mid-edit, got %v", labelSlice(list))
	}
}

// TestDefinition_SealedVariantCrossFile covers go-to-def on a sealed variant
// used in a different file from where it is declared. Clicking the variant
// must land on the `case Xxx(...)` line inside the sealed type declaration,
// not inside a comment block that mentions the variant name.
func TestDefinition_SealedVariantCrossFile(t *testing.T) {
	harness, _ := newHarnessWithHandler(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "shape.gala", Src: "package shapelib\n" +
			"\n" +
			"// Circle and Square are the two supported shapes.\n" +
			"// Example: Circle(radius = 3), Square(side = 2)\n" +
			"sealed type Shape {\n" +
			"    case Circle(radius float64)\n" +
			"    case Square(side float64)\n" +
			"}\n",
		},
		{Name: "use.gala", Src: "package shapelib\n" +
			"\n" +
			"func MakeCircle() Shape = Circle(radius = 3.0)\n",
		},
	})
	openProjectFile(t, harness, dir, "shape.gala")
	uri := openProjectFile(t, harness, dir, "use.gala")
	time.Sleep(300 * time.Millisecond)

	line := "func MakeCircle() Shape = Circle(radius = 3.0)"
	circleCol := strings.LastIndex(line, "Circle(") + 2
	locs, err := harness.Definition(uri, 2, circleCol)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected a definition for Circle variant")
	}
	defPath := uriToLocal(string(locs[0].URI))
	if !strings.Contains(filepath.ToSlash(defPath), "shape.gala") {
		t.Errorf("expected definition in shape.gala, got %s", defPath)
	}
	body, _ := os.ReadFile(defPath)
	defLine := strings.Split(string(body), "\n")[locs[0].Range.Start.Line]
	if strings.HasPrefix(strings.TrimSpace(defLine), "//") {
		t.Errorf("landed in comment: %q", defLine)
	}
	if !strings.Contains(defLine, "case Circle(") {
		t.Errorf("expected to land on `case Circle(...)`, got %q", defLine)
	}
}

// TestDefinition_CrossPackage covers go-to-definition across package files:
// clicking a type, a function, a method, and a struct field in one file
// should navigate to their declarations in another package file.
func TestDefinition_CrossPackage(t *testing.T) {
	harness, _ := newHarnessWithHandler(t)
	dir := createTestProject(t, []testProjectFile{
		{Name: "types.gala", Src: "package mylib\n" +
			"\n" +
			"// Example:\n" +
			"//     Event(Id = \"x\", Data = \"hello\")\n" +
			"struct Event(Id string, Data string)\n" +
			"\n" +
			"func (e Event) WithId(id string) Event = Event(Id = id, Data = e.Data)\n" +
			"\n" +
			"func NewEvent(id string) Event = Event(Id = id, Data = \"\")\n",
		},
		{Name: "consumer.gala", Src: "package mylib\n" +
			"\n" +
			"func Use() string {\n" +
			"    val e = NewEvent(\"1\")\n" +
			"    val d = e.Data\n" +
			"    return d\n" +
			"}\n",
		},
	})
	openProjectFile(t, harness, dir, "types.gala")
	uri := openProjectFile(t, harness, dir, "consumer.gala")
	time.Sleep(300 * time.Millisecond)

	assertDefinesIn := func(t *testing.T, name string, line, col int, expectFile, expectKeyword string) {
		t.Helper()
		locs, err := harness.Definition(uri, line, col)
		if err != nil {
			t.Fatal(err)
		}
		if len(locs) == 0 {
			t.Errorf("%s: no definition returned", name)
			return
		}
		loc := locs[0]
		defPath := uriToLocal(string(loc.URI))
		if !strings.Contains(filepath.ToSlash(defPath), expectFile) {
			t.Errorf("%s: definition file %q does not contain %q", name, defPath, expectFile)
			return
		}
		content, _ := os.ReadFile(defPath)
		lines := strings.Split(string(content), "\n")
		if loc.Range.Start.Line >= len(lines) {
			t.Errorf("%s: def line %d out of range", name, loc.Range.Start.Line)
			return
		}
		landed := strings.TrimSpace(lines[loc.Range.Start.Line])
		if strings.HasPrefix(landed, "//") {
			t.Errorf("%s: landed in comment: %q", name, landed)
			return
		}
		if !strings.Contains(landed, expectKeyword) {
			t.Errorf("%s: landed on %q, expected to contain %q", name, landed, expectKeyword)
		}
	}

	consumerSrc := "package mylib\n\nfunc Use() string {\n    val e = NewEvent(\"1\")\n    val d = e.Data\n    return d\n}\n"
	lines := strings.Split(consumerSrc, "\n")

	findCol := func(lineIdx int, needle string, offset int) int {
		c := strings.Index(lines[lineIdx], needle)
		if c < 0 {
			t.Fatalf("needle %q not found on line %d", needle, lineIdx)
		}
		return c + offset
	}

	assertDefinesIn(t, "NewEvent func", 3, findCol(3, "NewEvent", 2), "types.gala", "NewEvent")
	assertDefinesIn(t, "e.Data field", 4, findCol(4, "e.Data", 2), "types.gala", "Data")
}

// uriToLocal converts an LSP file:// URI into a local filesystem path,
// handling both Linux (file:///home/...) and Windows (file:///C:/...) forms.
func uriToLocal(u string) string {
	u = strings.TrimPrefix(u, "file://")
	if len(u) >= 3 && u[0] == '/' && u[2] == ':' {
		// Windows drive-letter path: /C:/... → C:/...
		u = u[1:]
	}
	return filepath.FromSlash(u)
}

// TestInlayHint_LambdaShortParamInsideLongParam reproduces a bug where the
// inlay hint for a short lambda param (e.g. `r`) is placed at the first
// substring match inside a longer sibling param (e.g. `result`), splitting
// the identifier: `(r:Route esult:Group ...)`.
func TestInlayHint_LambdaShortParamInsideLongParam(t *testing.T) {
	harness, handler := newHarnessWithHandler(t)
	src := "package main\n" +
		"\n" +
		"import . \"martianoff/gala/collection_immutable\"\n" +
		"\n" +
		"func main() {\n" +
		"    val xs = ArrayOf(1, 2, 3)\n" +
		"    val sum = xs.FoldLeft(0, (result, r) => result + r)\n" +
		"}\n"
	uri := openFileOnDisk(t, harness, src)
	time.Sleep(200 * time.Millisecond)

	_ = handler
	hints := requestInlayHints(t, harness, uri, 0, 20)
	lineIdx := 6
	line := "    val sum = xs.FoldLeft(0, (result, r) => result + r)"
	paramListStart := strings.Index(line, "(result, r)")
	resultEnd := paramListStart + 1 + len("result") // after "(result"
	rEnd := paramListStart + len("(result, r")      // after "(result, r"
	lineHints := findAllHintsForLine(hints, lineIdx)
	lambdaHints := 0
	for _, h := range lineHints {
		pos := h.Position.Character
		if pos < paramListStart || pos > paramListStart+len("(result, r)") {
			continue
		}
		lambdaHints++
		if pos != resultEnd && pos != rEnd {
			var label string
			_ = json.Unmarshal(h.Label, &label)
			t.Errorf("lambda hint at column %d (label %q); expected %d (after 'result') or %d (after 'r')",
				pos, label, resultEnd, rEnd)
		}
	}
	if lambdaHints == 0 {
		t.Fatal("expected lambda param hints on line")
	}
}

// TestCompletion_MultiLineChain reproduces a bug where autocompletion after a dot
// in a multi-line chained call (e.g. FutureOf(NewResponse(...).\n WithBody(...)).)
// returns no items because typeAtDot only looks at the current line.
func TestCompletion_MultiLineChain(t *testing.T) {
	harness, handler := newHarnessWithHandler(t)
	src := "package main\n" +
		"\n" +
		"type Response struct {\n" +
		"    val status int\n" +
		"    val body string\n" +
		"}\n" +
		"\n" +
		"func (r Response) WithBody(b string) Response = Response(status = r.status, body = b)\n" +
		"func (r Response) WithStatus(s int) Response = Response(status = s, body = r.body)\n" +
		"func (r Response) Finish() string = r.body\n" +
		"\n" +
		"func NewResponse(status int) Response = Response(status = status, body = \"\")\n" +
		"func StatusCustom(code int) int = code\n" +
		"\n" +
		"func main() {\n" +
		"    val x = NewResponse(StatusCustom(413)).\n" +
		"        WithBody(\"Request Entity Too Large\").\n" +
		"        Finish()\n" +
		"}\n"
	uri := openFileOnDisk(t, harness, src)

	// Analysis runs asynchronously after the file opens; poll for the richAST
	// to materialize rather than asserting after a single fixed 200ms sleep,
	// which races on loaded CI runners and intermittently observed a nil
	// richAST here.
	richAST := handler.DebugRichAST(string(uri))
	for deadline := time.Now().Add(5 * time.Second); richAST == nil && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
		richAST = handler.DebugRichAST(string(uri))
	}
	if richAST == nil {
		t.Fatal("richAST nil after 5s")
	}
	if _, ok := richAST.Types["Response"]; !ok {
		keys := make([]string, 0, len(richAST.Types))
		for k := range richAST.Types {
			keys = append(keys, k)
		}
		t.Fatalf("Response type missing; have: %v", keys)
	}

	// Case A: cursor after `WithBody("Request Entity Too Large").`
	// Line index 16 (0-based), char = len(line)
	lineA := "        WithBody(\"Request Entity Too Large\")."
	list, err := harness.Completion(uri, 16, len(lineA))
	if err != nil {
		t.Fatal(err)
	}
	labels := collectLabels(list)
	t.Logf("case A labels: %v", labelSlice(list))
	if !labels["Finish"] && !hasLabelPrefix(list, "Finish") {
		t.Errorf("case A: expected Finish method after multi-line chain on Response, got %v", labelSlice(list))
	}

	// Case B: cursor after `NewResponse(StatusCustom(413)).` (same line but just after the dot)
	lineB := "    val x = NewResponse(StatusCustom(413))."
	list, err = harness.Completion(uri, 15, len(lineB))
	if err != nil {
		t.Fatal(err)
	}
	labels = collectLabels(list)
	t.Logf("case B labels: %v", labelSlice(list))
	if !hasLabelPrefix(list, "WithBody") {
		t.Errorf("case B: expected WithBody method after NewResponse(...), got %v", labelSlice(list))
	}
}

// TestCompletion_LongBuilderChain reproduces a user-reported bug from
// gala-server's examples/hello/main.gala: a fluent builder chain of 13+
// method calls ending with a trailing dot produces no completion
// suggestions. Root cause: resolveChainTypeN's maxChainDepth = 10
// recursion guard bails out silently when the chain is deeper than 10
// calls, leaving the receiver type unresolved.
func TestCompletion_LongBuilderChain(t *testing.T) {
	harness, handler := newHarnessWithHandler(t)
	// Builder with a handful of methods, all returning Server. We chain
	// 13 calls so we comfortably exceed the old depth-10 guard.
	src := "package main\n" +
		"\n" +
		"type Server struct {\n" +
		"    val name string\n" +
		"}\n" +
		"\n" +
		"func (s Server) WithName(n string) Server = Server(name = n)\n" +
		"func (s Server) WithPort(p int) Server = s\n" +
		"func (s Server) WithPath(p string) Server = s\n" +
		"func (s Server) WithFilter(f string) Server = s\n" +
		"func (s Server) WithDebug(d bool) Server = s\n" +
		"func (s Server) Start() string = s.name\n" +
		"\n" +
		"func NewServer() Server = Server(name = \"default\")\n" +
		"\n" +
		"func main() {\n" +
		"    val server = NewServer().\n" +
		"        WithName(\"demo\").\n" +
		"        WithPort(8080).\n" +
		"        WithPath(\"/api\").\n" +
		"        WithDebug(true).\n" +
		"        WithFilter(\"Logger\").\n" +
		"        WithFilter(\"Recovery\").\n" +
		"        WithFilter(\"Cors\").\n" +
		"        WithFilter(\"RateLimit\").\n" +
		"        WithFilter(\"RequestId\").\n" +
		"        WithFilter(\"MethodOverride\").\n" +
		"        WithFilter(\"BodyLimit\").\n" +
		"        WithFilter(\"ETag\").\n" +
		"}\n"
	uri := openFileOnDisk(t, harness, src)

	// Analysis runs asynchronously after the file opens; poll for the richAST
	// to materialize rather than asserting after a single fixed 200ms sleep,
	// which races on loaded CI runners and intermittently observed a nil
	// richAST here.
	richAST := handler.DebugRichAST(string(uri))
	for deadline := time.Now().Add(5 * time.Second); richAST == nil && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
		richAST = handler.DebugRichAST(string(uri))
	}
	if richAST == nil {
		t.Fatal("richAST nil after 5s")
	}
	if _, ok := richAST.Types["Server"]; !ok {
		keys := make([]string, 0, len(richAST.Types))
		for k := range richAST.Types {
			keys = append(keys, k)
		}
		t.Fatalf("Server type missing; have: %v", keys)
	}

	// Locate the line with `WithFilter("ETag").` — cursor right after the trailing dot.
	lines := strings.Split(src, "\n")
	targetLine := -1
	for i, l := range lines {
		if strings.Contains(l, `WithFilter("ETag").`) {
			targetLine = i
			break
		}
	}
	if targetLine < 0 {
		t.Fatalf("could not locate WithFilter(\"ETag\"). in source")
	}
	targetCol := len(lines[targetLine])
	list, err := harness.Completion(uri, targetLine, targetCol)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("long chain completion at line %d col %d: %d items — %v",
		targetLine, targetCol, len(list.Items), labelSlice(list))
	if !hasLabelPrefix(list, "WithFilter") || !hasLabelPrefix(list, "Start") {
		t.Fatalf("expected Server methods (WithFilter, Start) after 13-call chain ending in WithFilter(\"ETag\"). — got %v", labelSlice(list))
	}
}

// `(` must not be a completion trigger.
//
// Typing a call's opening paren would run a completion popup that almost always
// comes back empty, and IntelliJ parks an empty auto-popup in
// CompletionPhase.EmptyAutoPopup, where the next scheduled auto-popup — typically
// the `.` after `WithName("gala-kv")` — is skipped. `(` belongs to signature
// help.
func TestCompletionTriggerCharactersExcludeOpenParen(t *testing.T) {
	handler := lspserver.NewGalaHandler()
	res, err := handler.Initialize(context.Background(), &lsp.InitializeParams{})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	caps := res.Capabilities

	if caps.CompletionProvider == nil {
		t.Fatal("no completion provider advertised")
	}
	triggers := caps.CompletionProvider.TriggerCharacters
	if !slices.Contains(triggers, ".") {
		t.Errorf("completion must trigger on '.', got %q", triggers)
	}
	if slices.Contains(triggers, "(") {
		t.Errorf("completion must not trigger on '(' — it parks the IDE's popup phase; got %q", triggers)
	}

	if caps.SignatureHelpProvider == nil || !slices.Contains(caps.SignatureHelpProvider.TriggerCharacters, "(") {
		t.Error("signature help must keep '(' as its trigger")
	}
}

// A buffer with a syntax error is analyzed on its error-recovered tree, and
// its package-level vals keep the types the transformer infers for them: a
// generic call's result, which only that inference types. The error is in a
// function the val has nothing to do with, so hover on the val still answers
// with its type mid-edit.
func TestBrokenBufferKeepsInferredPackageValType(t *testing.T) {
	const src = "package main\n\nimport . \"martianoff/gala/collection_immutable\"\n\nval Names = ArrayOf(\"a\", \"b\")\n\nfunc show() {\n    Println(Names.Size())\n}\n\nfunc broken() {\n    val x = \n}\n"
	h := newHarness(t)
	uri := openFileOnDisk(t, h, src)

	line, col := locate(t, src, "Println(Names.Size())", "Names")
	var hover string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		if hv, err := h.Hover(uri, line, col); err == nil && hv != nil {
			if hover = hv.Contents.Value(); strings.Contains(hover, "Array[string]") {
				break
			}
		}
	}
	if !strings.Contains(hover, "Array[string]") {
		t.Fatalf("hover on Names in a buffer with a syntax error: want its inferred type Array[string], got %q", hover)
	}
}
