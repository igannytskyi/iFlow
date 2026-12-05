package tuning

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// A zero set is every default, and every default is set: a bound left at
// zero would hold nothing.
func TestAZeroSetIsEveryDefault(t *testing.T) {
	t.Parallel()
	got := Set{}.Filled()
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Set{}.Filled() = %+v, want %+v", got, Default())
	}
	var unset func(path string, v reflect.Value)
	unset = func(path string, v reflect.Value) {
		if v.Kind() == reflect.Struct {
			for i := range v.NumField() {
				unset(path+"."+v.Type().Field(i).Name, v.Field(i))
			}
			return
		}
		if v.IsZero() {
			t.Errorf("Default()%s is zero", path)
		}
	}
	unset("", reflect.ValueOf(Default()))
}

// What the person changed is kept, and only that: the rest stays its
// default, which a later build may move.
func TestOnlyWhatThePersonChangedIsKept(t *testing.T) {
	t.Parallel()
	changed := Set{Agent: Agent{StallTime: Duration(20 * time.Minute)}, Flow: Flow{PackTokens: 24_000}}
	b, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	var kept map[string]map[string]any
	if err := json.Unmarshal(b, &kept); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]any{"agent": {"stall_time": "20m0s"}, "flow": {"pack_tokens": float64(24_000)}}
	if !reflect.DeepEqual(kept, want) {
		t.Errorf("json.Marshal(%+v) = %s, want %v", changed, b, want)
	}
	var read Set
	if err := json.Unmarshal(b, &read); err != nil {
		t.Fatal(err)
	}
	got := read.Filled()
	if got.Agent.StallTime.D() != 20*time.Minute || got.Flow.PackTokens != 24_000 || got.Agent.MaxSteps != Default().Agent.MaxSteps {
		t.Errorf("%s read back and filled = %+v, want the two changed and the rest defaults", b, got)
	}
}

// A duration is written as a person writes one, and one that is not is
// refused with what was expected.
func TestADurationIsWrittenAsAPersonWritesIt(t *testing.T) {
	t.Parallel()
	var d Duration
	if err := json.Unmarshal([]byte(`"90s"`), &d); err != nil || d.D() != 90*time.Second {
		t.Errorf(`Unmarshal("90s") = %v, %v; want 1m30s`, d.D(), err)
	}
	if err := json.Unmarshal([]byte(`"soon"`), &d); err == nil {
		t.Error(`Unmarshal("soon") was taken as a duration`)
	}
}
