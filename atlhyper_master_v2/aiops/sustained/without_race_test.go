package sustained

import "AtlHyper/common/norace"

// withoutRace 大量的流量模拟，与并发无关：带竞态检测时另起一次不带的，一起跑完
var withoutRace = norace.Register("TestBriefTroubleIsNotNewEvidenceOnceOver", "TestHowManyFewerRequestsCount", "TestLastingTroubleStaysNewEvidence", "TestUsualShapesStayQuiet", "TestWorseShapesAreFound")
