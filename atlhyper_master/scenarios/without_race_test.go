package scenarios

import "AtlHyper/common/norace"

// withoutRace 放几个小时到几天假时间的几个：重的，不带竞态检测单独跑。
// 同一套从收快照到通知的路，带竞态的由检测情形里抽的十二个（raceSample）与集群底层、封锁节点那几个走
var withoutRace = norace.Register(
	"TestDetectionScenarios", "TestRandomScenarios", "TestRandomScenarios_More", "TestRandomScenarios_Claims", "TestRandomScenarios_TenSeconds", "TestRandomScenarios_SameEveryTime", "TestSnapshotFlow_SameAsRecorded", "TestProcessSnapshot_StaysAffordable",
	"TestMemoryKill_ToldOnce", "TestMemoryFilling_Told", "TestMemoryFilling_LeaksAgainAndAgain", "TestStuckRollout_Told", "TestTelemetryGapNotice",
	"TestSustained_MasterRestartKeepsIncident", "TestSustained_MasterRestartBeforeOpening", "TestSustained_SwitchedOff", "TestSustained_AfterRelease",
	"TestNewUsual_StaysQuietThenWorseIsTold", "TestNewUsual_BackToNormalThenWorseIsTold", "TestNewUsual_MasterRestartAndUndo", "TestNewUsual_NoRequests", "TestNewUsual_CallersStayQuiet",
	"TestNewUsual_FixedErrorLine", "TestNewUsual_EntryFailsByChance", "TestOneCause", "TestClaims", "TestSlowOperation_ToldWhichOne", "TestPool_ReleasedAfterAnHourIsNotOdd", "TestNamelessMember_EmailStaysOnThePages",
)
