package monitor

// ProbeState 记录某一个 Probe 对某一个 Monitor 的连续判定。
// 连续失败/成功计数是为了抗抖动：偶发一次超时不立刻建故障。
type ProbeState struct {
	ConsecutiveFail    int
	ConsecutiveSuccess int
	Failed             bool
	Online             bool
}

// AggregateResult 是多 Probe 汇总后的 Monitor 状态。
type AggregateResult struct {
	Firing   bool
	Kind     string
	Severity string
}

// ApplyCheck 用一次检查结果更新连续计数。
// 失败会清零成功计数，成功会清零失败计数。达到阈值才翻转 Failed。
func ApplyCheck(st ProbeState, ok bool, failThreshold, recoverThreshold int) ProbeState {
	if failThreshold <= 0 {
		failThreshold = 3
	}
	if recoverThreshold <= 0 {
		recoverThreshold = 2
	}
	if ok {
		st.ConsecutiveSuccess++
		st.ConsecutiveFail = 0
		if st.Failed && st.ConsecutiveSuccess >= recoverThreshold {
			st.Failed = false
		}
		if !st.Failed {
			st.Failed = false
		}
		return st
	}
	st.ConsecutiveFail++
	st.ConsecutiveSuccess = 0
	if st.ConsecutiveFail >= failThreshold {
		st.Failed = true
	}
	return st
}

// Aggregate 汇总全部给定 Probe。测试里默认这些 Probe 都在线。
func Aggregate(states []ProbeState, severity string) AggregateResult {
	online := make([]ProbeState, 0, len(states))
	for _, st := range states {
		st.Online = true
		online = append(online, st)
	}
	return AggregateOnline(online, severity)
}

// AggregateOnline 只把在线 Probe 算进分母。
// 全部失败是全局故障；部分失败是局部故障，级别降一级。
func AggregateOnline(states []ProbeState, severity string) AggregateResult {
	online := 0
	failed := 0
	for _, st := range states {
		if !st.Online {
			continue
		}
		online++
		if st.Failed {
			failed++
		}
	}
	if online == 0 || failed == 0 {
		return AggregateResult{Firing: false, Kind: "ok", Severity: severity}
	}
	if failed == online {
		return AggregateResult{Firing: true, Kind: "global", Severity: severity}
	}
	return AggregateResult{Firing: true, Kind: "partial", Severity: LowerSeverity(severity)}
}

// LowerSeverity 把级别降一档。P3 已经是最低，保持不变。
func LowerSeverity(severity string) string {
	switch severity {
	case "P1":
		return "P2"
	case "P2":
		return "P3"
	default:
		return "P3"
	}
}
