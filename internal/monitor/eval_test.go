package monitor

import "testing"

func TestProbeFailsOnlyAfterThreeConsecutiveFailures(t *testing.T) {
	st := ProbeState{}
	st = ApplyCheck(st, false, 3, 2)
	st = ApplyCheck(st, false, 3, 2)
	if st.Failed {
		t.Fatal("two failures should not mark probe failed")
	}
	st = ApplyCheck(st, false, 3, 2)
	if !st.Failed {
		t.Fatal("three failures should mark probe failed")
	}
}

func TestProbeRecoversAfterTwoConsecutiveSuccesses(t *testing.T) {
	st := ProbeState{Failed: true, ConsecutiveFail: 3}
	st = ApplyCheck(st, true, 3, 2)
	if !st.Failed {
		t.Fatal("one success should not recover")
	}
	st = ApplyCheck(st, true, 3, 2)
	if st.Failed {
		t.Fatal("two successes should recover")
	}
}

func TestAggregateAllFailedIsGlobal(t *testing.T) {
	got := Aggregate([]ProbeState{{Failed: true}, {Failed: true}}, "P1")
	if got.Kind != "global" || got.Severity != "P1" || !got.Firing {
		t.Fatalf("%+v", got)
	}
}

func TestAggregatePartialFailureLowersSeverity(t *testing.T) {
	got := Aggregate([]ProbeState{{Failed: true}, {Failed: false}}, "P1")
	if got.Kind != "partial" || got.Severity != "P2" || !got.Firing {
		t.Fatalf("%+v", got)
	}
}

func TestAggregateIgnoresOfflineProbes(t *testing.T) {
	got := AggregateOnline([]ProbeState{
		{Failed: true, Online: true},
		{Failed: false, Online: false},
	}, "P2")
	if got.Kind != "global" || got.Severity != "P2" {
		t.Fatalf("%+v", got)
	}
}

func TestLowerSeverityKeepsP3(t *testing.T) {
	if LowerSeverity("P3") != "P3" {
		t.Fatal(LowerSeverity("P3"))
	}
}
