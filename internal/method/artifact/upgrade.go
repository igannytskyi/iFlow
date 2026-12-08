package artifact

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/igannytskyi/iflow/internal/method/meta"
)

// upgrade is a stage document as the model now has it: one written in an
// older version of its model, carried into this one, the rest as they are.
// What the older model said that this one no longer holds — how a unit was
// kinded, and the contract between units — is read and let go: migrating
// keeps the older document whole under legacy/.
func upgrade(s Stage, b []byte) ([]byte, error) {
	var head struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return nil, err
	}
	if s != Plan || head.Schema >= meta.PlanVersion {
		return b, nil
	}
	var old planBefore
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&old); err != nil {
		return nil, fmt.Errorf("a plan of version %d: %w", head.Schema, err)
	}
	return json.Marshal(old.upgrade(head.Schema))
}

// planBefore is a plan as versions 1 and 2 of the model kept it: a unit
// had a kind — or said whether it wrote the tests — and named what it gave
// the other units and used of theirs.
type planBefore struct {
	meta.Plan
	Units []workUnitBefore `json:"units"`
}

type workUnitBefore struct {
	meta.WorkUnit
	Kind     string            `json:"kind,omitempty"`
	Provides []json.RawMessage `json:"provides,omitempty"`
	Uses     []string          `json:"uses,omitempty"`
	Tests    bool              `json:"writes_tests,omitempty"`
}

func (p planBefore) upgrade(from int) meta.Plan {
	out := p.Plan
	out.Schema, out.UpgradedFrom = meta.PlanVersion, from
	out.Units = nil
	for _, u := range p.Units {
		out.Units = append(out.Units, u.WorkUnit)
	}
	return out
}
