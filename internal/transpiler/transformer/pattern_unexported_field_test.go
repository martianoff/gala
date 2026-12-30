package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPatternOnUnexportedFieldOfAnotherPackage pins GALA-E0154: a struct
// pattern that reads a field another package's struct does not export is
// rejected at the pattern, and one that does not read it, a pattern in the
// struct's own package, and a sealed case are accepted (#1863).
func TestPatternOnUnexportedFieldOfAnotherPackage(t *testing.T) {
	const shapes = `package shapes

struct Email(address string, Verified bool = false)

struct Box[T any](item T, Tag string)

sealed type Vault {
    case Secret(value string)
    case Open()
}

func MakeEmail(s string) Email = Email(s, true)

func MakeVault() Vault = Secret("x")

func inside(e Email) string = e match {
    case Email(a, _) => a
    case _ => ""
}
`
	const wantAddress = "field address of shapes.Email is unexported, so only package shapes can read it in a pattern"
	cases := []struct {
		name, body, want string
	}{
		{"a binding", "func f(e shapes.Email) string = e match {\n    case shapes.Email(a, _) => a\n    case _ => \"\"\n}\n", wantAddress},
		{"a named binding", "func f(e shapes.Email) string = e match {\n    case shapes.Email(address = a) => a\n    case _ => \"\"\n}\n", wantAddress},
		{"a literal", "func f(e shapes.Email) bool = e match {\n    case shapes.Email(\"a\", _) => true\n    case _ => false\n}\n", wantAddress},
		{"a literal of another type", "func f(e shapes.Email) bool = e match {\n    case shapes.Email(1, _) => true\n    case _ => false\n}\n", wantAddress},
		{"an any subject", "func f(e any) string = e match {\n    case shapes.Email(a, _) => a\n    case _ => \"\"\n}\n", wantAddress},
		{"a nested pattern", "func f(e Option[shapes.Email]) string = e match {\n    case Some(shapes.Email(a, _)) => a\n    case _ => \"\"\n}\n", wantAddress},
		{"a generic struct", "func f(b shapes.Box[int]) int = b match {\n    case shapes.Box(i, _) => i\n    case _ => 0\n}\n", "field item of shapes.Box is unexported"},

		{"a wildcard", "func f(e shapes.Email) bool = e match {\n    case shapes.Email(_, v) => v\n    case _ => false\n}\n", ""},
		{"a parenthesized wildcard", "func f(e shapes.Email) bool = e match {\n    case shapes.Email((_), v) => v\n    case _ => false\n}\n", ""},
		{"a named exported field", "func f(e shapes.Email) bool = e match {\n    case shapes.Email(Verified = v) => v\n    case _ => false\n}\n", ""},
		{"a sealed case", "func f(v shapes.Vault) string = v match {\n    case shapes.Secret(s) => s\n    case shapes.Open() => \"\"\n}\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := transpileInModule(t, map[string]string{
				"go.mod":             "module example.com/m\n\ngo 1.25\n",
				"gala.mod":           "module example.com/m\n",
				"shapes/shapes.gala": shapes,
				"main.gala":          "package main\n\nimport \"example.com/m/shapes\"\n\n" + tc.body,
			}, "main.gala")
			if tc.want == "" {
				require.NoError(t, err)
				assert.NotContains(t, out, ".address")
				assert.NotContains(t, out, ".value")
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0154")
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	_, err := transpileInModule(t, map[string]string{
		"go.mod":             "module example.com/m\n\ngo 1.25\n",
		"gala.mod":           "module example.com/m\n",
		"shapes/shapes.gala": shapes,
	}, "shapes/shapes.gala")
	require.NoError(t, err, "a pattern in the struct's own package reads every field")
}
