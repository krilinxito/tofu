package agent

import (
	"reflect"
	"testing"
)

func TestParseCodexQuota(t *testing.T) {
	for in, want := range map[string][]Quota{
		// The free plan's only window lasts a day.
		`{"rateLimits":{"limitId":"codex","primary":{"usedPercent":5,"windowDurationMins":1440,"resetsAt":100},"secondary":null}}`: {
			{Pool: "codex", Window: Window5h, Used: 5, Resets: 100, Minutes: 1440}},
		`{"rateLimits":{"primary":{"usedPercent":12.5,"windowDurationMins":300,"resetsAt":100},"secondary":{"usedPercent":130,"windowDurationMins":10080,"resetsAt":200}}}`: {
			{Pool: "codex", Window: Window5h, Used: 12.5, Resets: 100}, {Pool: "codex", Window: WindowWeek, Used: 100, Resets: 200}},
		`{"rateLimits":{"primary":{"usedPercent":3,"windowDurationMins":43200}}}`:                        {{Pool: "codex", Window: WindowWeek, Used: 3, Minutes: 43200}},
		`{"rateLimits":{"limitId":"codex_other","primary":{"usedPercent":90,"windowDurationMins":300}}}`: nil,
		`{"rateLimits":null}`: nil,
		`x`:                   nil,
	} {
		if got := ParseCodexQuota([]byte(in)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v", in, got)
		}
	}
}
