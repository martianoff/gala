package transformer_test

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"martianoff/gala/internal/transpiler/analyzer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConstantExpressionsFitAsInGo binds each constant expression, or
// division, to a val of the type written before it (none for the default
// type), and pins that GALA-E0091 rejects it exactly when Go rejects the same
// declaration: ok is Go's verdict, which go/types confirms for each case.
func TestConstantExpressionsFitAsInGo(t *testing.T) {
	// Points go/build at the SDK the importer reads.
	if !analyzer.GoImporterAvailable() {
		t.Skip("no Go SDK to type-check with")
	}
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		typ, expr string
		ok        bool
	}{
		// A shift.
		{"int8", "1 << 10", false},
		{"int8", "1 << 6", true},
		{"int8", "1 << 7", false},
		{"uint8", "1 << 7", true},
		{"int8", "1.0 << 3", true},
		{"uint64", "1 << 63", true},
		{"uint64", "1 << 64", false},
		{"int64", "-(1 << 63)", true},
		{"float64", "1 << 70", true},
		{"float32", "1 << 127", true},
		{"float32", "1 << 128", false},
		{"int8", "1 << n", true},
		{"", "1 << n", true},
		{"int8", "1024 >> 4", true},
		// A big constant inside an expression that ends up in range.
		{"", "(1 << 70) >> 60", true},
		{"int8", "(1 << 70) >> 68", true},
		{"", "(1 << 100) / (1 << 98)", true},
		{"", "(1 << 64) - (1 << 64)", true},
		{"", "(1 << 70) > 5", true},
		// The other integer operators.
		{"int8", "1000 % 300", true},
		{"int8", "1000 % 400", false},
		{"uint8", "^1", false},
		{"int8", "^1", true},
		{"uint8", "255 &^ 1", true},
		{"uint8", "255 | 256", false},
		{"uint8", "511 & 255", true},
		{"uint8", "511 ^ 256", true},
		// The default type.
		{"", "1 << 70", false},
		{"", "1 << 62", true},
		{"", "1 << 63", false},
		{"", "-(1 << 63)", true},
		{"", "1.0 << 70", false},
		{"", "9223372036854775808", false},
		{"", "9223372036854775807 + 1", false},
		{"", "9223372036854775808.0", true},
		{"", "'a' * 100000000", false},
		{"", "'a' * 1000", true},
		{"", "1e308 * 100", false},
		{"", "1e308 * 100 / 1000", true},
		{"", "math.MaxInt64 / 2", true},
		// A conversion.
		{"", "int8(200)", false},
		{"", "int8(-128)", true},
		{"", "int8(1 << 7)", false},
		{"", "uint8(255)", true},
		{"", "uint(-1)", false},
		{"", "uint64(1 << 63)", true},
		{"", "uint32(1 << 32 - 1)", true},
		{"", "int(1.5)", false},
		{"", "int(1.0)", true},
		{"", "int(1e3)", true},
		{"", "byte('a')", true},
		{"", "byte('€')", false},
		{"", "float32(1e40)", false},
		{"", "float32(1e-60)", true},
		{"", "float64(1 << 70)", true},
		{"", "string('a')", true},
		{"", "time.Duration(1 << 70)", false},
		{"", "time.Duration(1 << 40)", true},
		{"", "Small(300)", false},
		{"", "Small(100)", true},
		{"", "int8(n)", true},
		{"", "int8(int64(n) + 200)", true},
		// Division by a constant zero.
		{"", "10 / 0", false},
		{"", "10 % 0", false},
		{"", "1.5 / 0", false},
		{"", "1.0 / 0.0", false},
		{"", "10 / (2 - 2)", false},
		{"", "n / 0", false},
		{"", "n % 0", false},
		{"", "n / 0.0", false},
		{"", "(n + 1) / 0", false},
		{"", "-n / 0", false},
		{"", "(n << 1) / 0", false},
		{"", "int64(n) / 0", false},
		{"", "d / 0", false},
		{"", "math.MaxInt64 / 0", false},
		{"", "f / 0", true},
		{"", "f / 0.0", true},
		{"", "(f * 2) / 0", true},
		{"", "math.Inf(1) / 0", true},
		{"", "float64(n) / 0", true},
		{"", "0 / n", true},
		{"", "0 / 5", true},
		{"", "0.0 / 5", true},
		// Beside a value of a type that cannot hold the constant.
		{"", "b & 300", false},
		{"", "b | (1 << 10)", false},
		{"", "b & ^1", false},
		{"", "b &^ 1", true},
		{"", "b ^ 255", true},
		{"", "n & 300", true},
		{"", "5 / 2.0", true},
	}
	goImporter := importer.ForCompiler(token.NewFileSet(), "source", nil)
	const goDecls = "package p\n\nimport (\n\t\"math\"\n\t\"time\"\n)\n\ntype Small int8\n\nvar _ = math.Pi\n\nfunc g(n int, f float64, b byte, d time.Duration) {\n\tvar x "
	const galaDecls = "package main\n\nimport (\n    \"math\"\n    \"time\"\n)\n\ntype Small int8\n\nval pi = math.Pi\n\nfunc g(n int, f float64, b byte, d time.Duration) {\n    val x "
	for _, tt := range tests {
		t.Run(tt.typ+" "+tt.expr, func(t *testing.T) {
			decl := tt.typ + " = " + tt.expr
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "p.go", goDecls+decl+"\n\t_ = x\n}\n", 0)
			require.NoError(t, err)
			_, goErr := (&types.Config{Importer: goImporter}).Check("p", fset, []*ast.File{file}, nil)
			require.Equal(t, tt.ok, goErr == nil, "go: %v", goErr)

			_, err = trans.Transpile(galaDecls+decl+"\n    Println(x, d)\n}\n", "")
			if tt.ok {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0091")
		})
	}
}

// TestConstantOverflowMessages pins the message and place of each form.
func TestConstantOverflowMessages(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{"shift", "func f() int8 = 1 << 10", "3:16 the constant 1 << 10 cannot be an int8, the type expected here: it is out of the range of int8"},
		{"conversion", "func f() int8 = int8(200)", "3:21 the constant 200 cannot be an int8, the type it is converted to: it is out of the range of int8"},
		{"divisor", "func f(x int) int = x / 0", "3:24 the constant 0 cannot be the divisor of /: it is zero"},
		{"remainder", "func f(x int) int = x % (1 - 1)", "3:24 the constant (1 - 1) cannot be the divisor of %: it is zero"},
		{"package val", "val big = 1 << 70", "3:10 the constant 1 << 70 cannot be an int, the default type of a constant bound without a type: it is out of the range of int"},
		{"var", "func f() {\n    var big = 1 << 70\n    Println(big)\n}", "4:14 the constant 1 << 70 cannot be an int, the default type"},
		{"short declaration", "func f() {\n    big := 1 << 70\n    Println(big)\n}", "4:11 the constant 1 << 70 cannot be an int, the default type"},
		{"divide and assign", "func f() {\n    var x = 1\n    x /= 0\n    Println(x)\n}", "5:9 the constant 0 cannot be the divisor of /"},
		{"several names", "func f() {\n    val a, b int8 = 1, 1 << 10\n    Println(a, b)\n}", "4:23 the constant 1 << 10 cannot be an int8"},
		{"several vars", "func f() {\n    var a, b int8 = 300, 1\n    Println(a, b)\n}", "4:20 the constant 300 cannot be an int8"},
		{"several targets", "func f() {\n    var a int8 = 1\n    var b int8 = 2\n    a, b = 300, 1\n    Println(a, b)\n}", "6:11 the constant 300 cannot be an int8"},
		{"opaque type", "opaque type Level uint8\n\nfunc f() Level = Level(300)", "the constant 300 cannot be a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tt.input+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0091")
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

// TestConstantDivisorUncertainDividend pins that dividing by zero is left to
// Go where the dividend's type is not certain, and that a lambda's
// accumulator takes the float its body needs.
func TestConstantDivisorUncertainDividend(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	for _, body := range []string{
		"ArrayOf(1.5, 2.5).FoldLeft(0, (acc, x) => acc + x / 0)",
		"ArrayOf(1.5, 2.5).Map((x) => x / 0)",
	} {
		_, err := trans.Transpile("package main\n\nimport . \"martianoff/gala/collection_immutable\"\n\nfunc main() {\n    Println("+body+")\n}\n", "")
		require.NoError(t, err, body)
	}
}
