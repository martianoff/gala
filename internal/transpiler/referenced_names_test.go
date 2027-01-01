package transpiler

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReferencedNames(t *testing.T) {
	for _, tt := range []struct {
		text string
		want []string
	}{
		{`Max`, []string{"Max"}},
		{`Min + Lim() * Min`, []string{"Min", "Lim"}},
		{`Def.User.Name`, []string{"Def"}},
		{"Def.\n    User", []string{"Def"}},
		{`(x) => x.Map((y) => y + Max)`, []string{"x", "y", "Max"}},
		{`"no $User ${User}"`, nil},
		{"`User`", nil},
		{`'U'`, nil},
		{`"a \" User" + Max`, []string{"Max"}},
		{`s"<$User> ${Max + 1} User"`, []string{"User", "Max"}},
		{`s"$$User ${Def.User} ${"User"} $x"`, []string{"Def", "x"}},
		{`s"${Some("}").Map((v) => v)} User" + Max`, []string{"Some", "v", "Max"}},
		{`s"${s"$User"}"`, []string{"User"}},
		{`f"${Ratio}%.2f User"`, []string{"Ratio"}},
		{`1.5e3 * Two + 0xFF`, []string{"Two"}},
		{`s + f`, []string{"s", "f"}},
		{`naïve + _x1`, []string{"naïve", "_x1"}},
		{`"open User`, nil},
		{``, nil},
	} {
		assert.Equal(t, tt.want, ReferencedNames(tt.text), tt.text)
	}
}
