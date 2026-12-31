#!/usr/bin/env bash
# state.sh 没过时留下集群的样子：Pod、事件、各容器最后的日志。⛔ 不读 Secret
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
kubectl get pod,service,ingress --all-namespaces --output wide
kubectl get events --all-namespaces --field-selector type=Warning --sort-by=.lastTimestamp | tail -40 | cut -c1-400
kubectl top pod --all-namespaces --containers
for namespace in atlhyper data shop relay hosted ingress-nginx kube-system; do
  for pod in $(kubectl --namespace "$namespace" get pod --output name); do
    echo "--- $namespace $pod"
    kubectl --namespace "$namespace" describe "$pod" | grep -E "Restart Count|Reason|Exit Code|Warning"
    kubectl --namespace "$namespace" logs "$pod" --all-containers --prefix --tail=40 | grep -v "msg=request" | cut -c1-600
  done
done
sudo journalctl --unit='atlhyper-machine-*' --no-pager --lines=60 | cut -c1-600
sudo journalctl --unit=k3s --no-pager --lines=60 | cut -c1-400
exit 0
