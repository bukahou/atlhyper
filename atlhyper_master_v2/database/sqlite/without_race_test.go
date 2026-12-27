package sqlite

import "AtlHyper/common/norace"

// withoutRace 从每一个旧版本各升级一遍、每一版各核对一遍：一步接一步做，与并发无关，版本越多越久。
// 重的，不带竞态检测单独跑
var withoutRace = norace.Register("TestMigrate_EveryVersionWithData", "TestSchemaImage_SameAsDirectMigration")
