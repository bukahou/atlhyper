package model

import (
	"strings"

	"github.com/distribution/reference"
)

// PlanRepositoryChange 换镜像时镜像仓库也变了：From 是现在的，To 是要换成的（都写全：仓库地址 + 路径，不带标签）
type PlanRepositoryChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// RepositoryChangeOf 两个镜像的仓库不同时给出两边的全名；是同一个（没写地址的按 docker.io 算，几种写法认作同一个）、
// 或有一个读不出来时为 nil
func RepositoryChangeOf(current, next string) *PlanRepositoryChange {
	from, to := repositoryName(current), repositoryName(next)
	if from == "" || to == "" || from == to {
		return nil
	}
	return &PlanRepositoryChange{From: from, To: to}
}

// repositoryName 镜像仓库的全名「地址/路径」（按 distribution/reference 补全：postgres = docker.io/library/postgres）；读不出来为空串
func repositoryName(image string) string {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return ""
	}
	return strings.ToLower(reference.Domain(named)) + "/" + reference.Path(named) // 地址不分大小写
}
