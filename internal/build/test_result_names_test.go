package build

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resultNameTests name their cases with what a result line has around a
// name. test2json cuts the name on such a line at its first " (", so these
// cases were reported as "the test did not finish".
const resultNameTests = `

import "strings"
import . "martianoff/gala/test"

func TestNames(t T) T = RunCases[int, int](t,
    (sub, in, want) => Eq(sub, in, want),
    Case[int, int](Name = "plain", Input = 1, Expected = 1),
    Case[int, int](Name = "ends with a number (60)", Input = 1, Expected = 1),
    Case[int, int](Name = "a number (61) in the middle", Input = 1, Expected = 1),
    Case[int, int](Name = "same prefix (1)", Input = 1, Expected = 1),
    Case[int, int](Name = "same prefix (2)", Input = 1, Expected = 2),
    Case[int, int](Name = "same prefix", Input = 1, Expected = 1),
    Case[int, int](Name = "elapsed (0.00s)", Input = 1, Expected = 1),
    Case[int, int](Name = "words (in parentheses)", Input = 1, Expected = 1),
    Case[int, int](Name = "holds --- PASS: other (0.00s)", Input = 1, Expected = 1),
    Case[int, int](Name = "--- FAIL: starts like a result", Input = 1, Expected = 1),
    Case[int, int](Name = "trailing space ", Input = 1, Expected = 1),
    Case[int, int](Name = strings.Repeat("long ", 250) + "(1)", Input = 1, Expected = 1),
)

func TestParent(t T) T = t.Run("sub (1)", (s) => s).Error("parent (2) broke")
`

var wantResultNames = map[string]string{
	"TestNames":                                         "fail a subtest failed",
	"TestNames/plain":                                   "pass ",
	"TestNames/ends with a number (60)":                 "pass ",
	"TestNames/a number (61) in the middle":             "pass ",
	"TestNames/same prefix (1)":                         "pass ",
	"TestNames/same prefix (2)":                         "fail expected 2, got 1",
	"TestNames/same prefix":                             "pass ",
	"TestNames/elapsed (0.00s)":                         "pass ",
	"TestNames/words (in parentheses)":                  "pass ",
	"TestNames/holds --- PASS: other (0.00s)":           "pass ",
	"TestNames/--- FAIL: starts like a result":          "pass ",
	"TestNames/trailing space":                          "pass ",
	"TestNames/" + strings.Repeat("long ", 250) + "(1)": "pass ",
	"TestParent":                                        "fail parent (2) broke",
	"TestParent/sub (1)":                                "pass ",
}

// runTestProject runs `gala test` on a project, with goCache as the Go build
// cache, and returns its JUnit report and its error.
func runTestProject(t *testing.T, goCache string, files map[string]string) (junitTestSuites, error) {
	t.Helper()
	projectDir := newForeignGenGoProject(t, "example.com/names", files)
	setEnvForTest(t, "GOCACHE", goCache)
	chdirForTest(t, projectDir)
	b, err := NewBuilder(projectDir, "test", false)
	require.NoError(t, err)
	reportPath := filepath.Join(t.TempDir(), "junit.xml")
	testErr := b.RunTests(TestOptions{JUnitPath: reportPath})
	if testErr != nil && isToolchainEnvError(testErr.Error()) {
		t.Skipf("Go toolchain unavailable/mismatched in this environment: %v", testErr)
	}
	data, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var doc junitTestSuites
	require.NoError(t, xml.Unmarshal(data, &doc), string(data))
	return doc, testErr
}

// Both routes, a package-main root's test binary and a subpackage's
// `go test`, report every case under its own name.
func TestRunTests_NamesThatLookLikeResultLines(t *testing.T) {
	doc, testErr := runTestProject(t, t.TempDir(), map[string]string{
		"main.gala":         "package main\n\nfunc main() {\n    Println(\"main\")\n}\n",
		"main_test.gala":    "package main" + resultNameTests,
		"sub/sub.gala":      "package sub\n\nfunc Sub() int = 1\n",
		"sub/sub_test.gala": "package sub" + resultNameTests,
	})
	require.Error(t, testErr)
	require.Len(t, doc.Suites, 2)
	for _, suite := range doc.Suites {
		got := map[string]string{}
		for _, tc := range suite.TestCases {
			outcome, message, _ := outcomeOf(tc)
			got[tc.Name] = outcome + " " + message
		}
		assert.Equal(t, wantResultNames, got, suite.Name)
	}
}

// A test that exits the process with status 0 never finished: the run fails,
// as its summary says, though the test binary's exit status is success.
func TestRunTests_UnfinishedTestFails(t *testing.T) {
	const exits = `

import "os"
import . "martianoff/gala/test"

func TestDone(t T) T = t

func TestExits(t T) T {
    os.Exit(0)
    t
}
`
	tests := []struct {
		name  string
		files map[string]string
	}{
		{name: "package main root", files: map[string]string{
			"main.gala":      "package main\n\nfunc main() {\n    Println(\"main\")\n}\n",
			"main_test.gala": "package main" + exits,
		}},
		{name: "library", files: map[string]string{
			"names.gala":      "package names\n\nfunc One() int = 1\n",
			"names_test.gala": "package names" + exits,
		}},
	}
	goCache := t.TempDir() // the runs share the compiled standard library
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, testErr := runTestProject(t, goCache, tc.files)
			require.Error(t, testErr)
			assert.Equal(t, [2]int{2, 1}, [2]int{doc.Tests, doc.Failures})
		})
	}
}

// test2json does not read the elapsed time of a result line whose name it
// cut; the report takes it from the line. The parent's later output, filed
// under the cut name, stays with the parent.
func TestTestReport_CutNames(t *testing.T) {
	report, _, _ := readReport(t, eventStream(
		`{"Action":"run",`+pkgMain+`,"Test":"TestT"}`,
		`{"Action":"run",`+pkgMain+`,"Test":"TestT/n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/n","Output":"--- PASS: TestT/n (0.250s)\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestT/n","Elapsed":0.25}`,
		`{"Action":"run",`+pkgMain+`,"Test":"TestT/n (60)"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/n (60)","Output":"=== RUN   TestT/n (60)\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/n","Output":"--- PASS: TestT/n (60) (0.125s)\r\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/n","Output":"    ERROR: parent check\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestT/n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT","Output":"--- FAIL: TestT (0.500s)\n"}`,
		`{"Action":"fail",`+pkgMain+`,"Test":"TestT","Elapsed":0.5}`,
		`{"Action":"fail",`+pkgMain+`,"Elapsed":0.6}`,
	), false)
	var got [][3]string
	for _, tc := range decodeJUnit(t, report).Suites[0].TestCases {
		outcome, message, _ := outcomeOf(tc)
		got = append(got, [3]string{tc.Name, tc.Time, outcome + " " + message})
	}
	assert.Equal(t, [][3]string{
		{"TestT", "0.500", "fail parent check"},
		{"TestT/n", "0.250", "pass "},
		{"TestT/n (60)", "0.125", "pass "},
	}, got)
}

// A line break in a name ends its result line before the elapsed time, so
// parentheses that end the line are the name's.
func TestTestReport_NameWithLineBreak(t *testing.T) {
	report, _, _ := readReport(t, eventStream(
		`{"Action":"run",`+pkgMain+`,"Test":"TestT"}`,
		`{"Action":"run",`+pkgMain+`,"Test":"TestT/wait (3s)"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/wait (3s)","Output":"=== RUN   TestT/wait (3s)\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/wait (3s)","Output":"then retry\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/wait","Output":"--- PASS: TestT/wait (3s)\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/wait","Output":"then retry (0.001s)\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestT/wait","Elapsed":3}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT","Output":"--- PASS: TestT (0.002s)\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestT","Elapsed":0.002}`,
		`{"Action":"pass",`+pkgMain+`,"Elapsed":0.1}`,
	), false)
	assert.Zero(t, report.failureCount())
	cases := decodeJUnit(t, report).Suites[0].TestCases
	require.Len(t, cases, 2)
	assert.Equal(t, "TestT/wait (3s)", cases[1].Name)
	assert.Equal(t, "0.000", cases[1].Time)
}

// A process that ends after a subtest's result line, before test2json sends
// the result's event, leaves only its parent unfinished. What the package
// printed is shown although go test passed it.
func TestTestReport_ExitAfterSubtest(t *testing.T) {
	report, stdout, _ := readReport(t, eventStream(
		`{"Action":"run",`+pkgMain+`,"Test":"TestT"}`,
		`{"Action":"run",`+pkgMain+`,"Test":"TestT/setup"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/setup","Output":"--- PASS: TestT/setup (0.001s)\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/setup","Output":"about to exit\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT/setup","Output":"ok  \tgala-build-workspace/gen\t0.1s\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestT/setup","Elapsed":0.1}`,
	), false)
	assert.Equal(t, 1, report.failureCount())
	assert.Contains(t, stdout, "about to exit\n")
	assert.NotContains(t, stdout, "ok  \t", "the package did not pass")
	suite := decodeJUnit(t, report).Suites[0]
	assert.Equal(t, "0.100", suite.Time)
	cases := suite.TestCases
	require.NotNil(t, cases[0].Failure)
	assert.Equal(t, "the test did not finish", cases[0].Failure.Message)
	assert.Nil(t, cases[1].Failure)
	assert.Equal(t, "0.001", cases[1].Time)
}

// Under go test, a process that exits with status 0 inside a test has its
// package's pass event filed under that test, which did not pass.
func TestTestReport_ExitUnderGoTest(t *testing.T) {
	report, stdout, _ := readReport(t, eventStream(
		`{"Action":"run",`+pkgMain+`,"Test":"TestExits"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestExits","Output":"=== RUN   TestExits\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestExits","Output":"about to exit\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestExits","Output":"ok  \tgala-build-workspace/gen\t0.1s\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestExits","Elapsed":0.1}`,
	), false)
	assert.Equal(t, 1, report.failureCount())
	assert.Contains(t, stdout, "about to exit\n")
	suite := decodeJUnit(t, report).Suites[0]
	assert.Equal(t, "0.100", suite.Time)
	require.NotNil(t, suite.TestCases[0].Failure)
	assert.Equal(t, "the test did not finish", suite.TestCases[0].Failure.Message)
}

// A test can print a line that reads as its own result (output of a child
// process, say). The outcome is still the one test2json gives.
func TestTestReport_PrintedResultLine(t *testing.T) {
	report, _, _ := readReport(t, eventStream(
		`{"Action":"run",`+pkgMain+`,"Test":"TestT"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT","Output":"--- FAIL: TestT (0.00s)\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT","Output":"--- PASS: TestT (0.002s)\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestT","Elapsed":0.002}`,
		`{"Action":"pass",`+pkgMain+`,"Elapsed":0.1}`,
	), false)
	assert.Zero(t, report.failureCount())
	assert.Equal(t, "0.002", decodeJUnit(t, report).Suites[0].TestCases[0].Time)
}

// test2json splits a line longer than 1024 bytes, so the framing of a test
// with a name that long comes in several events.
func TestTestReport_LongName(t *testing.T) {
	name := "TestT/" + strings.Repeat("long ", 250) + "(1)"
	line := "--- PASS: " + name + " (0.002s)"
	report, _, _ := readReport(t, eventStream(
		`{"Action":"run",`+pkgMain+`,"Test":"TestT"}`,
		`{"Action":"run",`+pkgMain+`,"Test":"`+name+`"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"`+name+`","Output":"`+("=== RUN   " + name)[:1024]+`"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"`+name+`","Output":"`+("=== RUN   " + name)[1024:]+`\n"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"`+strings.TrimSuffix(name, " (1)")+`","Output":"`+line[:1024]+`"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"`+strings.TrimSuffix(name, " (1)")+`","Output":"`+line[1024:]+`\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"`+strings.TrimSuffix(name, " (1)")+`"}`,
		`{"Action":"output",`+pkgMain+`,"Test":"TestT","Output":"--- PASS: TestT (0.003s)\n"}`,
		`{"Action":"pass",`+pkgMain+`,"Test":"TestT","Elapsed":0.003}`,
		`{"Action":"pass",`+pkgMain+`,"Elapsed":0.1}`,
	), false)
	assert.Zero(t, report.failureCount())
	cases := decodeJUnit(t, report).Suites[0].TestCases
	require.Len(t, cases, 2)
	assert.Equal(t, name, cases[1].Name)
	assert.Equal(t, "0.002", cases[1].Time)
	assert.Empty(t, cases[1].SystemOut, "framing is not the test's output")
}

// A failure only the report knows of still fails the run.
func TestFinishTestRun_UnfinishedTest(t *testing.T) {
	report, _, _ := readReport(t, eventStream(
		`{"Action":"run",`+pkgMain+`,"Test":"TestExits"}`,
		`{"Action":"pass",`+pkgMain+`,"Elapsed":0.1}`,
	), false)
	var out bytes.Buffer
	require.Error(t, finishTestRun(report, nil, "", "example.com/proj", &out))
	assert.Contains(t, out.String(), "TestExits\n      the test did not finish\n")
}
