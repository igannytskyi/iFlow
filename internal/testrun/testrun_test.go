package testrun

import (
	"strings"
	"testing"
)

// A linker's warning on a build that succeeded is not a build that failed;
// what a failed build said is.
func TestOnlyAFailedBuildIsUnbuilt(t *testing.T) {
	warned := `{"ImportPath":"x/ui.test","Action":"build-output","Output":"# x/ui.test\nld: warning: ignoring duplicate libraries: '-lobjc'\n"}
{"Action":"run","Package":"x/ui","Test":"TestA"}
{"Action":"pass","Package":"x/ui","Test":"TestA"}
`
	r, err := ReadGo([]byte(warned), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Unbuilt != "" || !r.Results["TestA"].Passed {
		t.Errorf("a warning read as %+v", r)
	}
	failed := `{"ImportPath":"bf [bf.test]","Action":"build-output","Output":"./a_test.go:2:12: undefined: y\n"}
{"ImportPath":"bf [bf.test]","Action":"build-fail"}
{"Action":"fail","Package":"bf","FailedBuild":"bf [bf.test]"}
`
	r, err = ReadGo([]byte(failed), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Unbuilt, "undefined: y") {
		t.Errorf("a failed build read as %+v", r)
	}
}
