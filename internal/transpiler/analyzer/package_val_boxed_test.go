package analyzer

import (
	"testing"

	"martianoff/gala/internal/parser"
)

// TestInferredBoxVarIsBoxed: a package-level val or var initialized by a bare
// reference to a box var is a box too (#1686, #1701), whichever file declares
// either and in whichever order, through a chain of such bindings. A val or
// var initialized by a plain var is not.
func TestInferredBoxVarIsBoxed(t *testing.T) {
	dir := t.TempDir()
	const mainSrc = "package pv\n\nvar Copied = Total\n\nvar Chain = Copied\n"
	mainPath := writeGalaFile(t, dir, "a.gala", mainSrc)
	writeGalaFile(t, dir, "b.gala", "package pv\n\nvar FromMain = Chain\n\n"+
		"var Total Immutable[int] = NewImmutable(1)\n\nval V = Total\n\nval FromVal = V\n\nvar Plain = 1\n\n"+
		"var FromPlain = Plain\n\nval ValFromPlain = Plain\n")
	p := parser.NewAntlrGalaParser()
	rich, err := NewGalaAnalyzer(p, nil).AnalyzeParsed(p.ParseFile(mainSrc), mainPath)
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	tests := []struct {
		name  string
		boxed bool
	}{
		{"Total", true},
		{"Copied", true},
		{"Chain", true},
		{"FromMain", true},
		{"V", true},
		{"FromVal", true},
		{"FromPlain", false},
		{"ValFromPlain", false},
	}
	want := valType(t, rich, "Total")
	for _, tc := range tests {
		if got := rich.PackageVals[tc.name].Boxed; got != tc.boxed {
			t.Errorf("%s: Boxed = %v, want %v", tc.name, got, tc.boxed)
		}
		if got := valType(t, rich, tc.name); tc.boxed && got != want {
			t.Errorf("%s: type = %q, want %q", tc.name, got, want)
		}
	}
}
