package artifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/igannytskyi/iflow/internal/method/meta"
)

// A plan of an older version is read as this one: what the older model
// said that this one no longer holds — a unit's kind, the contract between
// units — is let go, and the plan says it was carried forward.
func TestAnOlderPlanIsReadAsThisVersion(t *testing.T) {
	for _, old := range []string{
		`{"schema":1,"name":"n","specification":"SPEC-001","phases":1,"intermediate_states_valid":"yes",
"units":[{"id":"WU-001-01","phase":1,"class":"C3","scope":["ui/a_test.go"],"criteria":["CR-001-01"],"title":"tests","writes_tests":true},
 {"id":"WU-001-02","phase":1,"class":"C3","scope":["ui/app.go"],"criteria":["CR-001-01"],"title":"code","provides":["func (u *UI) quiet() bool"]}]}`,
		`{"schema":2,"name":"n","specification":"SPEC-001","phases":1,"intermediate_states_valid":"yes",
"units":[{"id":"WU-001-01","phase":1,"class":"C3","scope":["ui/a_test.go"],"criteria":["CR-001-01"],"kind":"tests","uses":["quiet"]},
 {"id":"WU-001-02","phase":1,"class":"C3","scope":["ui/app.go"],"criteria":["CR-001-01"],"kind":"code",
  "provides":[{"file":"ui/app.go","name":"quiet","kind":"method","of":"UI","signature":"func (u *UI) quiet() bool"}]}]}`,
	} {
		b, err := upgrade(Plan, []byte(old))
		if err != nil {
			t.Fatal(err)
		}
		var p meta.Plan
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		if ps := meta.Validate(p); len(ps) > 0 {
			t.Fatalf("the plan read does not hold to the model: %v", ps)
		}
		if p.UpgradedFrom == 0 || len(p.Units) != 2 || !slices.Equal(p.Units[1].Scope, []string{"ui/app.go"}) {
			t.Errorf("read as %+v", p)
		}
	}
}

// A plan of version 1 on disk is said, dry, and written, migrating: in
// this version, the older JSON kept under legacy/, the record told.
func TestAVersionOnePlanIsMigrated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "c")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	v1 := `{"schema":1,"name":"c","specification":"SPEC-001","phases":1,"intermediate_states_valid":"yes","units":[{"id":"WU-001-01","phase":1,"class":"C3","scope":["a.go"],"criteria":["CR-001-01"],"provides":["func A()"]}]}`
	if err := os.WriteFile(JSONFile(dir, Plan), []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Migrate(dir, true)
	if err != nil || !slices.Contains(m.Written, string(Plan)) || len(m.Problems) > 0 {
		t.Fatalf("dry: %+v %v", m, err)
	}
	if b, _ := os.ReadFile(JSONFile(dir, Plan)); string(b) != v1 {
		t.Fatal("a dry migration wrote")
	}
	if _, err := Migrate(dir, false); err != nil {
		t.Fatal(err)
	}
	var p meta.Plan
	if _, err := LoadJSON(dir, Plan, &p); err != nil || p.Schema != meta.PlanVersion || p.UpgradedFrom != 1 {
		t.Fatalf("migrated plan %+v %v", p, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, LegacyDir, "02-plan.json")); string(b) != v1 {
		t.Error("the older plan was not kept")
	}
	rec, _ := ReadRecord(dir)
	if len(rec) != 1 || rec[0].Stage != "migrated" {
		t.Errorf("the record was not told: %+v", rec)
	}
}
