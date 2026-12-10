package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRedeclaredBinding covers GALA-E0145: a local val or var declared again
// in the scope that already declares its name, which Go rejects ("x
// redeclared in this block"). Shadowing in an inner block, a lambda or a
// match arm stays legal.
func TestRedeclaredBinding(t *testing.T) {
	trans := newDefaultsTranspiler()

	rejected := []struct {
		name, src, msg string
	}{
		{"two vals in one block", `func main() {
    val x = 1
    val x = x + 1
    Println(x)
}`, "'x' is already declared in this scope, by the val on line 4"},
		{"a var over a val", `func main() {
    val x = 1
    var x = 2
    x = x + 1
    Println(x)
}`, "'x' is already declared in this scope, by the val on line 4"},
		{"a val over a parameter", `func f(n int) int {
    val n = 5
    n + 1
}

func main() {
    Println(f(1))
}`, "'n' is already declared in this scope, as a parameter"},
		{"a val over a lambda's parameter", `func main() {
    val g = (k int) => {
        val k = k * 2
        return k
    }
    Println(g(3))
}`, "'k' is already declared in this scope, as a parameter"},
		{"a val over a type parameter", `func f[T any](x T) T {
    val T = 1
    Println(T)
    x
}

func main() {
    Println(f(2))
}`, "'T' is already declared in this scope, as a parameter"},
		{"a val over a receiver's type parameter", `struct Box[T any](V T)

func (b Box[T]) M() int {
    val T = 1
    T
}

func main() {
    Println(Box(V = 2).M())
}`, "'T' is already declared in this scope, as a parameter"},
		{"two vals in an inner block", `func main() {
    if true {
        val y = 1
        val y = 2
        Println(y)
    }
}`, "'y' is already declared in this scope, by the val on line 5"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0145")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	accepted := []struct {
		name, src string
	}{
		{"a val shadowing in an inner block", `func main() {
    val x = 1
    if x > 0 {
        val x = 2
        Println(x)
    }
    Println(x)
}`},
		{"a val shadowing in a lambda", `func main() {
    val x = 1
    val f = (n int) => {
        val x = n * 2
        return x
    }
    Println(x, f(2))
}`},
		{"a lambda parameter shadowing a val", `func main() {
    val x = 1
    val f = (x int) => x * 2
    Println(x, f(2))
}`},
		{"a match binding shadowing a val", `func main() {
    val x = 1
    val r = Some(5) match {
        case Some(x) => x
        case _ => 0
    }
    Println(x, r)
}`},
		{"a bind over a val it reads", `func f(a Option[int]) Option[int] {
    val x = 100
    bind y = a.Map((v) => v + x)
    Some(y)
}

func main() {
    Println(f(Some(5)))
}`},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.NoError(t, err)
		})
	}
}

// TestUnusedBindingShadowedEverywhere covers GALA-E0102 for a val whose every
// apparent read is of another variable of the same name, declared in an inner
// scope: a match arm's binding, a bind's parameter. Go rejects the outer val
// as unused, so GALA does.
func TestUnusedBindingShadowedEverywhere(t *testing.T) {
	trans := newDefaultsTranspiler()

	cases := []struct {
		name, src, msg string
	}{
		{"match bindings", `func g(t Tuple[int, int]) int {
    val a = 1
    val b = 2
    t match {
        case (b, a) => b * 10 + a
    }
}

func main() {
    Println(g((1, 2)))
}`, "unused val 'a'"},
		{"a bind of the same name", `func f(a Option[int]) Option[int] {
    val x = 100
    bind x = a
    Some(x + 1)
}

func main() {
    Println(f(Some(5)))
}`, "unused val 'x'"},
		{"an inner block's val", `func main() {
    val x = 1
    if true {
        val x = 2
        Println(x)
    }
}`, "unused val 'x'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0102")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	// A read before the inner declaration, or in its initializer, still
	// counts, as does one in a destructuring's value, which is evaluated
	// before the names it declares.
	accepted := []string{
		`func pair(n int) Tuple[int, int] = (n, n + 1)

func main() {
    val x = 1
    if true {
        val (a, x) = pair(x)
        Println(a, x)
    }
}`,
		`func main() {
    val x = 1
    if true {
        Println(x)
        val x = 2
        Println(x)
    }
}`,
		`func main() {
    val x = 1
    if true {
        val x = x + 1
        Println(x)
    }
}`,
	}
	for _, src := range accepted {
		_, err := trans.Transpile("package main\n\n"+src+"\n", "")
		require.NoError(t, err, src)
	}
}
