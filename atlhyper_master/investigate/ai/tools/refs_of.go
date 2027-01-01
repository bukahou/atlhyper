package tools

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 工具参数 → 引用的对象（各工具的 Refs 共用）

func kindRef(kind, namespace, name string) []toolkit.Ref {
	if r, ok := toolkit.RefOfKind(kind, namespace, name); ok {
		return []toolkit.Ref{r}
	}
	return nil
}

// entityKeyRef 实体键 namespace/type/name（节点是 _cluster/node/<名字> 或 /node/<名字>）
func entityKeyRef(key string) []toolkit.Ref {
	if key == "" {
		return nil
	}
	ns, typ, name := aiops.SplitEntityKey(key)
	if typ == toolkit.RefNode {
		ns = ""
	}
	return kindRef(typ, ns, name)
}

// serviceRef 链路、日志只按服务名过滤（命名空间取曲线时从快照里认）
func serviceRef(name string) []toolkit.Ref {
	if name == "" {
		return nil
	}
	return []toolkit.Ref{{Kind: toolkit.RefService, Name: name}}
}

// serviceRefIn 知道命名空间时带上（同名服务分得开）
func serviceRefIn(namespace, name string) []toolkit.Ref {
	if namespace == "" || name == "" {
		return serviceRef(name)
	}
	return serviceRef(namespace + "/" + name)
}

func incidentRef(id string) []toolkit.Ref {
	if id == "" {
		return nil
	}
	return []toolkit.Ref{{Kind: toolkit.RefIncident, Name: id}}
}
