// Package portable 放 SQLite、PostgreSQL、MySQL（TiDB）写出来是同一句的语句：每张表的读、写与扫描。
// 一种数据库的方言嵌着它，只另写自己不一样的那些（写进去时撞了唯一约束怎么办、取 JSON 里的一项、返回刚写的那一行等）。
//
// 放进来的语句要能同时过 PostgreSQL 与 TiDB 两个解析器，不用只有一家认的函数，几家的意思也一样；拿不准的留在各自的方言里。
// 占位符一律写 ?，写法不同的在驱动那一层换。认驱动报的错、表结构与种子数据不在这里。
package portable

import "AtlHyper/atlhyper_master/store/database"

// Dialect 整张表的语句都通用的那几张；只有一部分通用的，方言自己的那张表嵌着这里的同名类型
type Dialect struct{}

func (Dialect) UserIdentity() database.UserIdentityDialect       { return &userIdentityDialect{} }
func (Dialect) Command() database.CommandDialect                 { return &commandDialect{} }
func (Dialect) AIConversation() database.AIConversationDialect   { return &aiConversationDialect{} }
func (Dialect) AIKey() database.AIKeyDialect                     { return &aiKeyDialect{} }
func (Dialect) AIProvider() database.AIProviderDialect           { return &aiProviderDialect{} }
func (Dialect) AIProviderModel() database.AIProviderModelDialect { return &aiProviderModelDialect{} }
func (Dialect) ChangeEvent() database.ChangeEventDialect         { return &changeEventDialect{} }
func (Dialect) AlertCondition() database.AlertConditionDialect   { return &alertConditionDialect{} }
