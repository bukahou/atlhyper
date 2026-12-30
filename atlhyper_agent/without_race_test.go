package agent

import "AtlHyper/common/norace"

// withoutRace 量内存的：带着竞态检测要多用几倍，量了不作数
var withoutRace = norace.Register("TestAgent_FloodStaysUnderItsMemory")
