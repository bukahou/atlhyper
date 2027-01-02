// Package engines 程序认得哪几种数据库：引用了哪种的包，哪种就登记上（database.RegisterEngine）。
// 按 MASTER_DB_TYPE 取一套的地方都引用本包；加一种数据库，在这里加一行
package engines

import (
	_ "AtlHyper/atlhyper_master/store/database/mysql"
	_ "AtlHyper/atlhyper_master/store/database/sqlite"
)
