package alertcond

import "time"

// 给 alertcond_test 包的端到端测试用：换时钟、跑一轮

func (s *Service) SetClockForTest(now func() time.Time) { s.now = now }
func (s *Service) TickForTest()                         { s.tick() }
