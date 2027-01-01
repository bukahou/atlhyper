package cluster

// VolumeSourceLocal PersistentVolume.VolumeSourceType 的一种：机器上的一块盘或一个目录
const VolumeSourceLocal = "Local"

// WholeDiskVolumes 用量其实是整块盘的 PVC（「命名空间/名字」）各在哪台节点上；没有 Pod 挂着的不知道在哪，为空。
//
// K8s 报 local 类型的卷（k3s 自带的本地存储建的就是）时，报的是它所在文件系统的容量与用量：
// 同一块盘上的几个卷数字一模一样，也与那台节点的磁盘是同一件事。
func (s *ClusterSnapshot) WholeDiskVolumes() map[string]string {
	out := map[string]string{}
	if s == nil {
		return out
	}
	local := map[string]bool{}
	for i := range s.PersistentVolumes {
		if s.PersistentVolumes[i].VolumeSourceType == VolumeSourceLocal {
			local[s.PersistentVolumes[i].Name] = true
		}
	}
	if len(local) == 0 {
		return out
	}
	for i := range s.PersistentVolumeClaims {
		if pvc := &s.PersistentVolumeClaims[i]; local[pvc.VolumeName] {
			out[pvc.Namespace+"/"+pvc.Name] = ""
		}
	}
	for i := range s.Pods {
		p := &s.Pods[i]
		for _, vol := range p.Volumes {
			key := p.Summary.Namespace + "/" + vol.Source
			if _, ok := out[key]; ok && vol.Type == "PVC" && p.Summary.NodeName != "" {
				out[key] = p.Summary.NodeName // local 的卷钉在一台节点上，挂着它的 Pod 都在那台
			}
		}
	}
	return out
}
