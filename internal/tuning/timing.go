package tuning

import (
	"sync"

	"github.com/igannytskyi/iflow/config"
)

// Timing is how the framework's own mechanism is paced: how long it waits
// between two looks, how long it gives what it starts to stop. Nobody tunes
// these per run; they are config/timing.json, which says why each is what
// it is, so that no amount of time is written into code.
type Timing struct {
	Racy      Duration `json:"racy"`
	DialFirst Duration `json:"dial_first"`
	DialMost  Duration `json:"dial_most"`
	Poll      Duration `json:"poll"`
	Drain     Duration `json:"drain"`
	Frame     Duration `json:"frame"`
	Intake    Duration `json:"intake"`
	Header    Duration `json:"header"`
	Grace     Duration `json:"grace"`
	Told      Duration `json:"told"`
	Login     Duration `json:"login"`
	Ahead     Duration `json:"ahead"`
}

// Timings is the framework's pacing, read once.
var Timings = sync.OnceValue(func() Timing {
	var t Timing
	if _, err := config.Read("timing.json", &t); err != nil {
		// The file is built into the program; one that does not read is a
		// defect of the build, which its tests fail on, never of a run.
		panic("config/timing.json: " + err.Error())
	}
	return t
})
