package sustained

import "AtlHyper/common/norace"

// withoutRace 大量的流量模拟，与并发无关：重的，不带竞态检测单独跑
var withoutRace = norace.Register("TestBriefTroubleIsNotNewEvidenceOnceOver", "TestHowManyFewerRequestsCount", "TestLastingTroubleStaysNewEvidence", "TestUsualShapesStayQuiet", "TestWorseShapesAreFound",
	"TestSlowOperation_NothingChanged", "TestSlowOperation_AcceptedAsUsual", "TestSlowOperation_AgainstItself", "TestSlowOperation_OnTheEdge")
