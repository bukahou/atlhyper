package atlhyper_agent_v2

import (
	"fmt"

	"AtlHyper/atlhyper_agent_v2/config"
	platformrepo "AtlHyper/atlhyper_agent_v2/repository/platform"
	sdkpkg "AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/atlhyper_agent_v2/sdk/impl/netcheck"
	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/atlhyper_agent_v2/service/platformcheck"
	"AtlHyper/common/selfresource"
)

// resolverPath 容器的 DNS 设置：集群域名与 DNS 的地址从这里认
const resolverPath = "/etc/resolv.conf"

// newPlatformChecks 集群底层的检查：连接由 SDK 一层建，身份与 K8s 客户端相同，不另要权限
func newPlatformChecks(k8sClient sdkpkg.K8sClient, agent config.AgentConfig) (service.PlatformCheckService, error) {
	client, err := netcheck.NewClient(k8sClient.RestConfig())
	if err != nil {
		return nil, fmt.Errorf("集群底层的检查: %w", err)
	}
	return platformcheck.NewService(platformrepo.NewProbeRepository(client), platformcheck.Options{
		PodNamespace: selfresource.K8sNamespaceOr(agent.PodNamespace), PodName: selfresource.K8sPodNameOr(agent.PodName),
		Resolver: platformcheck.ReadResolver(resolverPath),
	}), nil
}
