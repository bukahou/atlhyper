package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/atlhyper_master_v2/service"
)

// Store 获取 Store 实例（供测试使用）
func (m *Master) Store() datahub.Store {
	return m.store
}

// Bus 获取 CommandBus 实例（供测试使用）
func (m *Master) Bus() mq.CommandBus {
	return m.bus
}

// Database 获取 Database 实例（供测试使用）
func (m *Master) Database() *database.DB {
	return m.database
}

// Service 获取 Service 实例（供测试使用）
func (m *Master) Service() service.Service {
	return m.service
}
