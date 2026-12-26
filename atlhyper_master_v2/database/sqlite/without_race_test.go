package sqlite

import "AtlHyper/common/norace"

// withoutRace 从每一个旧版本各升级一遍、每一版各核对一遍：一步接一步做，与并发无关，版本越多越久；
// 带竞态检测时另起一次不带的，一起跑完
var withoutRace = norace.Register("TestMigrate_EveryVersionWithData", "TestSchemaImage_SameAsDirectMigration")
