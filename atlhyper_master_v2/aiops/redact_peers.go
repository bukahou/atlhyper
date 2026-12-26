package aiops

// 被调方的主机取自链路段的属性，与错误分组、链路一样是内容级：没有链路权限的人只看得到「集群外面的一个地址」「数据库 redis」。
// 数据库的种类与库名在服务拓扑上人人看得到，照给

// PeersPermission 看被调方主机要的权限。网关与 AI 工具都按它裁（取值与网关权限表一致，网关的测试核对）
const PeersPermission = "traces.read"

// WithoutPeers 去掉被调方主机的副本；不改原对象
func (inc *Incident) WithoutPeers() *Incident {
	if inc.Blamed == nil && (inc.CoGroup == nil || inc.CoGroup.Shared == nil) {
		return inc
	}
	cp := *inc
	cp.Blamed = inc.Blamed.WithoutPeer()
	if inc.CoGroup != nil {
		g := *inc.CoGroup
		g.Shared = g.Shared.withoutPeer()
		cp.CoGroup = &g
	}
	return &cp
}

// WithoutPeers 详情去掉被调方主机的副本
func (d *IncidentDetail) WithoutPeers() *IncidentDetail {
	cp := *d
	cp.Incident = *d.Incident.WithoutPeers()
	return &cp
}

// WithoutPeer 外部地址清空主机名，数据库清空地址
func (b *DependencyBlame) WithoutPeer() *DependencyBlame {
	if b == nil {
		return nil
	}
	cp := *b
	cp.Address = ""
	if b.Kind == SharedExternal {
		cp.Name = ""
	}
	return &cp
}

func (s *SharedObject) withoutPeer() *SharedObject {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Address = ""
	if s.Kind == SharedExternal {
		cp.Name = ""
	}
	return &cp
}
