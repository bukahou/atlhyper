package middleware

import (
	"slices"
	"testing"
)

// 每一级恰好拥有声明的权限：高级继承低级，且不多出任何一项。
func TestPermissionsFor_CumulativeAndExact(t *testing.T) {
	want := map[int][]Permission{}
	var acc []Permission
	for level := RoleMember; level <= RoleAdmin; level++ {
		acc = append(acc, levelGrants[level]...)
		want[level] = slices.Clone(acc)
	}
	for level, perms := range want {
		got := PermissionsFor(level)
		slices.Sort(got)
		slices.Sort(perms)
		if !slices.Equal(got, perms) {
			t.Errorf("level %d: got %v, want %v", level, got, perms)
		}
	}
}

// 0 级（访客 = 成员）只含集群状态与形状：内容级 / 凭据 / 写操作 / 配置一律不得出现。
func TestLevelZero_HasNoSensitivePermission(t *testing.T) {
	sensitive := []Permission{
		PermWorkloadEnvRead, PermLogsRead, PermTracesRead, PermCommandsRead,
		PermGitHubStatusRead, PermAIChat,
		PermSecretRead, PermPodLogsRead, PermClusterOperate, PermAuditRead,
		PermNotifyManage, PermAIAnalyze, PermAISettingsRead,
		PermSecretContentRead, PermUserManage, PermMailManage, PermAISettingsWrite, PermGitHubManage, PermClustersManage,
	}
	for _, p := range sensitive {
		if Allowed(RoleMember, p) {
			t.Errorf("0 级不得拥有 %s", p)
		}
	}
}

func TestAllowed_Boundaries(t *testing.T) {
	cases := []struct {
		level int
		perm  Permission
		want  bool
	}{
		{RoleMember, PermClusterRead, true},
		{RoleMember, PermLogsStatsRead, true},
		{RoleMember, PermLogsRead, false},
		{RoleViewer, PermLogsRead, true},
		{RoleViewer, PermAIChat, true},
		{RoleViewer, PermSecretRead, false},
		{RoleOperator, PermSecretRead, true},
		{RoleOperator, PermSecretContentRead, false}, // Secret 的内容只给 Admin
		{RoleAdmin, PermSecretContentRead, true},
		{RoleOperator, PermClusterOperate, true},
		{RoleOperator, PermUserManage, false},
		{RoleAdmin, PermUserManage, true},
		{RoleOperator, PermMailManage, false}, // 发件服务器决定登录的验证码寄到哪里
		{RoleAdmin, PermMailManage, true},
		{RoleOperator, PermClustersManage, false}, // 集群注册表与令牌签发只给 Admin
		{RoleAdmin, PermClustersManage, true},
		{RoleAdmin, PermClusterRead, true},
		{-1, PermClusterRead, false}, // 越界 level 一律拒绝
		{99, PermClusterRead, false},
	}
	for _, c := range cases {
		if got := Allowed(c.level, c.perm); got != c.want {
			t.Errorf("Allowed(%d, %s) = %v, want %v", c.level, c.perm, got, c.want)
		}
	}
}

// 每个权限只在一级里授予一次（防止表里重复登记导致分档含糊）。
func TestLevelGrants_NoDuplicates(t *testing.T) {
	seen := map[Permission]int{}
	for level, perms := range levelGrants {
		for _, p := range perms {
			if prev, ok := seen[p]; ok {
				t.Errorf("%s 同时出现在 level %d 与 %d", p, prev, level)
			}
			seen[p] = level
		}
	}
}

// 集群注册表管理（登记、签发令牌）属于系统配置，最低 3 级。
func TestClustersManage_IsAdminOnly(t *testing.T) {
	if got := MinLevelFor(PermClustersManage); got != RoleAdmin {
		t.Errorf("clusters.manage 的最低等级 = %d, want %d", got, RoleAdmin)
	}
	if PermClustersManage != "clusters.manage" {
		t.Errorf("权限名 = %q, want clusters.manage", PermClustersManage)
	}
}

// 1 级能删自己的对话（与能对话同一级）：删的只能是自己的，由服务层核对归属；0 级不能
func TestViewerCanDeleteOwnConversation(t *testing.T) {
	if MinLevelFor(PermAIConversationDelete) != RoleViewer || MinLevelFor(PermAIConversationDelete) != MinLevelFor(PermAIChat) {
		t.Errorf("删对话要 %d 级，能对话要 %d 级：应同为 1 级", MinLevelFor(PermAIConversationDelete), MinLevelFor(PermAIChat))
	}
	if Allowed(RoleMember, PermAIConversationDelete) {
		t.Error("0 级不能删对话")
	}
}

// 全部角色等级从低到高、连续：MCP 入口按它为每一级备工具清单（成员可以是任何一级）
func TestRoleLevels_AllLevelsInOrder(t *testing.T) {
	got := RoleLevels()
	want := []int{RoleMember, RoleViewer, RoleOperator, RoleAdmin}
	if len(got) != len(want) {
		t.Fatalf("RoleLevels() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("RoleLevels() = %v, want %v", got, want)
		}
	}
}
