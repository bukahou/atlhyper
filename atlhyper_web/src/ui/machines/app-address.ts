/** 应用往哪里送：几段能照抄的写法。地址是安装脚本在那台机器上开好之后报回来的 */
import type { MachineDetail } from "@/api/machines";

type Receiver = NonNullable<MachineDetail["apps"]["receiver"]>;

/** 写 127.0.0.1 不写 localhost：有的运行时先试 IPv6，那边没有开 */
export const machineEndpoint = (r: Receiver): string => `http://127.0.0.1:${r.httpPort}`;

export const containerEndpoint = (r: Receiver): string => `http://host.docker.internal:${r.httpPort}`;

export const plainExample = (r: Receiver): string => `export OTEL_SERVICE_NAME=orders\nexport OTEL_EXPORTER_OTLP_ENDPOINT=${machineEndpoint(r)}\nexport OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`;

export const dockerRunExample = (r: Receiver): string =>
  `docker run --add-host=host.docker.internal:host-gateway \\\n  -e OTEL_SERVICE_NAME=orders \\\n  -e OTEL_EXPORTER_OTLP_ENDPOINT=${containerEndpoint(r)} \\\n  -e OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf \\\n  your-image`;

export const composeExample = (r: Receiver): string =>
  `services:\n  orders:\n    extra_hosts: ["host.docker.internal:host-gateway"]\n    environment:\n      OTEL_SERVICE_NAME: orders\n      OTEL_EXPORTER_OTLP_ENDPOINT: ${containerEndpoint(r)}\n      OTEL_EXPORTER_OTLP_PROTOCOL: http/protobuf`;

/** Docker 默认的网段都在 172.16.0.0/12 里面 */
export const firewallCommand = (r: Receiver): string => `sudo ufw allow proto tcp from 172.16.0.0/12 to ${r.dockerAddress} port ${r.grpcPort},${r.httpPort}`;
