package tools

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
)

const codeSourceToolName = "code_source"

type codeSourceParams struct {
	Namespace string `json:"namespace" jsonschema:"服务的命名空间（链路里的 service.namespace）"`
	Service   string `json:"service" jsonschema:"服务名（链路里的名字）"`
	// Environment 说明与上限见 environmentProp
	Environment string `json:"environment,omitempty"`
}

// codeSourceTool 服务的代码来源：与设置 · 代码来源、服务详情同一份（codelocate）；私有且不在可读名单里、或确认不了能不能读的仓库不写名字
func codeSourceTool(src CodeSourceReader) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[codeSourceParams]{
		Name: codeSourceToolName,
		Description: "查一个服务的代码来源：仓库、线上跑的提交（几个 Pod 版本不同时分别列出各自的 Pod 数）、各项靠什么认出来的" +
			"（image = 镜像的 OCI 标注，resource = 应用自报的 vcs.* 资源属性，version = 镜像标签或 service.version 末尾的提交号，registration = 人工登记）、" +
			"缺什么、登记与自动发现不一致时两边都给。读代码、看提交前先用它找仓库与线上提交：按线上的提交读，不按默认分支。",
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 仓库名与提交号（私有仓库名本身也是内容）
		Label:       toolkit.LabelCode,
		Refine:      environmentProp,
		Handler: func(ctx context.Context, clusterID string, p codeSourceParams) (string, error) {
			if src == nil {
				return "", fmt.Errorf("代码来源没有接上")
			}
			list, err := src.Sources(ctx, clusterID)
			if err != nil {
				return "", fmt.Errorf("查代码来源失败: %w", err)
			}
			var rows []map[string]any
			for _, r := range list.Data {
				if r.Namespace != p.Namespace || r.Service != p.Service || (p.Environment != "" && r.Environment != p.Environment) {
					continue
				}
				rows = append(rows, codeSourceRow(r))
			}
			if len(rows) == 0 {
				return fmt.Sprintf("这个集群里没见过服务 %s/%s（环境 %q），也没有它的登记", p.Namespace, p.Service, p.Environment), nil
			}
			return marshal(map[string]any{"namespace": p.Namespace, "service": p.Service, "sources": rows})
		},
	})
}

// codeSourceRow 给模型的一行：读不了的仓库只说读不了（⛔ 不写仓库名，与 GitHub 工具的仓库范围一致）
func codeSourceRow(r model.ServiceCodeSource) map[string]any {
	hidden := r.Readable == model.CodeReadablePrivateNotAllowed || r.Readable == model.CodeReadableUnknown
	repo, url := r.Repo, r.RepoURL
	var conflict any
	if hidden {
		repo, url = "", ""
	} else if r.Conflict != nil {
		conflict = r.Conflict
	}
	return map[string]any{
		"environment": r.Environment, "seen": r.Seen, "state": r.State, "missing": r.Missing,
		"repo": repo, "repoUrl": url, "repoBasis": r.RepoBasis, "readable": r.Readable, "subdir": r.Subdir,
		"live": r.Live, "conflict": conflict, "hints": r.Hints,
	}
}
