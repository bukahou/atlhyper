#!/bin/sh
# Installs the AtlHyper Agent on this machine. It sends to AtlHyper: the metrics of the machine, which of its scripts ran, and what
# was chosen in the web UI of logs, containers and what the applications on it report.
#
#   install:                  sudo sh atlhyper-machine.sh --to https://atlhyper.example.com --token atlm_...
#   update, or fetch changed settings, with the address and token it has:  sudo sh atlhyper-machine.sh --update
#   remove everything again:  sudo sh atlhyper-machine.sh --remove
#
# The Agent is made of two official programs, run as systemd services, each under a user of its own without any privileges:
#   node_exporter                 reads CPU, memory, disks, network, temperatures and the timers of systemd; listens on 127.0.0.1 only
#   the OpenTelemetry Collector   reads the logs, sends everything to the address above, and keeps it on disk while that cannot be reached
# With containers chosen, a second Collector watches Docker. That one may use the socket of Docker and read its log files,
# which is as much as root may do. With applications chosen, a third one takes what they send with OpenTelemetry; it listens on
# 127.0.0.1 and on the address Docker gives to this machine, for the containers. Nothing is opened to the outside.
# A small command, atlhyper-run, notes the runs of scripts started by cron. Everything is in the places below, under names of its
# own: a node_exporter or a Collector that is on this machine already is neither used nor touched, not when removing either.
set -eu
umask 022

PROGRAMS=/opt/atlhyper-machine
SETTINGS=/etc/atlhyper-machine
STATE=/var/lib/atlhyper-machine # what has not been sent yet
DOCKER_STATE=/var/lib/atlhyper-machine-docker
APPS_STATE=/var/lib/atlhyper-machine-apps
RUNS=/var/lib/atlhyper-machine-runs # what atlhyper-run notes, one directory per user
RUN_COMMAND=/usr/local/bin/atlhyper-run
UNITS=/etc/systemd/system
EXPORTER_USER=atlhyper-machine # a system user that owns nothing and cannot log in
EXPORTER_UNIT=atlhyper-machine-node-exporter.service
COLLECTOR_UNIT=atlhyper-machine-collector.service
DOCKER_UNIT=atlhyper-machine-docker.service
APPS_UNIT=atlhyper-machine-apps.service
ALL_UNITS="$APPS_UNIT $DOCKER_UNIT $COLLECTOR_UNIT $EXPORTER_UNIT"

# Versions are fixed, downloads are compared with the checksums of the official releases
NODE_EXPORTER_VERSION=1.8.2
NODE_EXPORTER_SHA256_amd64=6809dd0b3ec45fd6e992c19071d6b5253aed3ead7bf0686885a51d85c6643c66
NODE_EXPORTER_SHA256_arm64=627382b9723c642411c33f48861134ebe893e70a63bcc8b3fc0619cd0bfac4be
# The "k8s" distribution is the smallest official one that can keep data on disk; it does not need Kubernetes
COLLECTOR_VERSION=0.151.0
COLLECTOR_SHA256_amd64_k8s=5cbc5b1e1699bcb825838844fc5a6ccbe83e2417729421d626b7045fc324fe09
COLLECTOR_SHA256_arm64_k8s=70273fc5c0dbfcaa98960f241656c2616030db8221430680e758d80a0fffc0a2
# Only the full one, "contrib", can watch Docker. It is used on machines where containers are chosen and Docker runs
COLLECTOR_SHA256_amd64_contrib=5230d1e1ad0599a396427fc4c4dab6add94b008bc4375d393b907092a50908b2
COLLECTOR_SHA256_arm64_contrib=d21c712ead236860c38c5a2b8d1cc2fcaf1435231188bfc490a911c98aa5a466

NEEDED_MB=900         # programs, their download, and up to 300 MB that has not been sent
NEEDED_DOCKER_MB=1600 # the same with containers
NEEDED_APPS_MB=200    # more with applications
FIRST_PORT=19110  # of node_exporter, on 127.0.0.1; the next free one is used when it is taken

to='' token='' update='' remove='' work=''

say() { printf '%s\n' "$*"; }

fail() {
  printf '\nNot installed: %s\n' "$1" >&2
  shift
  for line in "$@"; do printf '  %s\n' "$line" >&2; done
  exit 1
}

usage() { sed -n '2,19s/^# \{0,1\}//p' "$0"; }

parse_arguments() {
  while [ $# -gt 0 ]; do
    case $1 in
      --to) [ $# -ge 2 ] || fail "--to needs an address"; to=$2; shift ;;
      --token) [ $# -ge 2 ] || fail "--token needs a token"; token=$2; shift ;;
      --update) update=yes ;;
      --remove) remove=yes ;;
      -h | --help) usage; exit 0 ;;
      *) fail "unknown option $1" "See: sh $0 --help" ;;
    esac
    shift
  done
}

# ---------- before anything is changed ----------

check_system() {
  [ "$(uname -s)" = Linux ] || fail "this is $(uname -s); only Linux is supported"
  [ -d /run/systemd/system ] || fail "this system does not run systemd" \
    "Systems without it (Alpine, most containers) are not supported."
  [ "$(id -u)" = 0 ] || fail "root is needed" "Run it with sudo."
}

check_tools() {
  missing=''
  for tool in awk cat curl cut df grep head mktemp readlink sed sha256sum systemctl tar tr uname; do
    command -v "$tool" >/dev/null 2>&1 || missing="$missing $tool"
  done
  [ -z "$missing" ] || fail "these commands are missing:$missing"

  version=$(systemctl --version | sed -n '1s/^systemd \([0-9]*\).*/\1/p')
  [ "${version:-0}" -ge 235 ] || fail "systemd ${version:-of this system} is too old; 235 or newer is needed"

  case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "this machine is $(uname -m); only x86_64 and arm64 are supported" ;;
  esac

  mkdir -p "${PROGRAMS%/*}"
}

check_space() {
  needed=$NEEDED_MB
  if [ -n "$watch_docker" ]; then needed=$NEEDED_DOCKER_MB; fi
  if [ -n "$take_apps" ]; then needed=$((needed + NEEDED_APPS_MB)); fi
  free=$(df -Pm "${PROGRAMS%/*}" | awk 'NR == 2 { print $4 }')
  [ "$free" -ge "$needed" ] || fail "$free MB free on ${PROGRAMS%/*}; $needed MB are needed"
}

check_arguments() {
  if [ -n "$update" ]; then
    [ -r "$SETTINGS/connection.env" ] || fail "nothing of it is installed on this machine, so there is no address and token to use" \
      "Copy the whole command from the web UI: Settings, Clusters, Add a machine."
    [ -n "$to" ] || to=$(sed -n 's/^ATLHYPER_TO=//p' "$SETTINGS/connection.env")
    [ -n "$token" ] || token=$(sed -n 's/^ATLHYPER_TOKEN=//p' "$SETTINGS/connection.env")
  fi
  [ -n "$to" ] && [ -n "$token" ] || fail "--to and --token are both needed" \
    "Copy the whole command from the web UI: Settings, Clusters, Add a machine."
  to=${to%/}
  # both are written into a settings file: only what an address and a token are made of
  printf '%s' "$to" | grep -Eq '^https?://[][A-Za-z0-9.:_-]+$' || fail "$to is not an address" \
    "It has to look like https://atlhyper.example.com or http://192.0.2.10:8080, without a path."
  printf '%s' "$token" | grep -Eq '^atlm_[A-Za-z0-9_-]{43,}$' || fail "this is not a token of a machine" \
    "It starts with atlm_ and is shown once, when the machine is added. A new one can be made in the web UI."
}

# ask <path> <file for the answer>: sets $code to the HTTP status, or stops with the reason
ask() {
  result=0
  code=$(curl --silent --show-error --connect-timeout 10 --max-time 20 --header "@$work/authorization" \
    --output "$2" --write-out '%{http_code}' "$to$1" 2>"$work/error") || result=$?
  case $result in
    0) return ;;
    5 | 6) fail "the name in $to cannot be resolved on this machine" "$(cat "$work/error")" ;;
    7) fail "$to cannot be reached from this machine" "$(cat "$work/error")" \
      "Is the address right, and does a firewall allow this machine to open connections to it?" ;;
    28) fail "$to does not answer" "$(cat "$work/error")" "A firewall may be dropping the connection." ;;
    35 | 51 | 58 | 59 | 60 | 66 | 77 | 80 | 82 | 83 | 90 | 91) fail "the certificate of $to is not accepted on this machine" "$(cat "$work/error")" \
      "Is it issued by a private authority? Add that authority to the certificates this system trusts." ;;
    *) fail "asking $to failed" "$(cat "$work/error")" ;;
  esac
}

check_connection() {
  say "Asking $to ..."
  (umask 077; printf 'Authorization: Bearer %s\n' "$token" >"$work/authorization")
  tries=0
  while :; do
    ask /ingest/v1/status "$work/status"
    case $code in
      200) grep -q '^machine=' "$work/status" || fail "$to answers, but it is not AtlHyper" ;;
      401) fail "the token is not accepted" "It was replaced, or the machine was removed. Make a new one in the web UI." ;;
      3??) fail "$to redirects to another address" "Use the address it redirects to, usually the one starting with https://." ;;
      404) fail "$to answers, but does not take in machines" "It is not AtlHyper, or an AtlHyper older than this feature." ;;
      *) fail "$to answers with an error ($code)" "Try again in a few minutes." ;;
    esac
    ! grep -q '^station=true' "$work/status" || break
    tries=$((tries + 1)) # it asks for data all the time; right after a restart it takes a moment
    [ $tries -lt 10 ] || fail "the Station of this machine's cluster is not taking in data" \
      "It is not connected to AtlHyper, runs an older version, or was installed without telemetry." \
      "The page \"Environment\" of that cluster says which."
    sleep 3
  done
  name=$(sed -n 's/^machine=//p' "$work/status")
  before=$(sed -n 's/^received=//p' "$work/status")
  say "Connected. This machine is \"$name\" there."
  case $to in http://*) say "Note: $to is not encrypted: the token and what is sent can be read on the way." ;; esac
}

# ---------- what to collect, and what of it can be read here ----------

plan() { sed -n "s/^$1=//p" "$work/plan"; }

read_plan() {
  ask /ingest/v1/plan "$work/plan"
  [ "$code" = 200 ] || fail "$to did not say what to collect on this machine ($code)" "Try again in a few minutes."
  watch_docker='' take_apps='' apps_state='' apps_docker='' journal_groups='' file_groups='' docker_state='' docker_logs='' logs_state=''
  plan file >"$work/files"
  check_journal
  check_files
  check_docker
  check_apps
}

# as_service <groups> <command>: runs it the way the Collector will run: a user of its own, no privileges, only these groups
as_service() {
  systemd-run --quiet --pipe --wait --property=DynamicUser=yes --property=NoNewPrivileges=yes --property=CapabilityBoundingSet= \
    --property=SupplementaryGroups="$1" /bin/sh -c "$2" 2>/dev/null
}

has_group() { grep -q "^$1:" /etc/group; }

check_journal() {
  level=$(plan logs)
  [ "$level" != off ] || return 0
  if ! command -v journalctl >/dev/null 2>&1; then
    logs_state=missing
    say "The system log is not collected: this machine has no journalctl."
  elif has_group systemd-journal && as_service systemd-journal 'journalctl --quiet --lines=1 >/dev/null' </dev/null; then
    logs_state=ok journal_groups=systemd-journal
    if [ "$level" = all ]; then say "Collecting the system log, all of it."; else say "Collecting the system log, warnings and above."; fi
  else
    logs_state=denied
    say "The system log is not collected: the group systemd-journal cannot read it on this machine."
  fi
}

# readable <groups>: for every line of $work/files whether the Collector could read all the files it stands for
# With an empty IFS an unquoted variable is only expanded to file names, never split
readable() {
  # shellcheck disable=SC2016
  as_service "$1" 'IFS=; while read -r pattern; do ok=yes; for f in $pattern; do [ -d "$f" ] || [ -r "$f" ] || ok=no; done; echo $ok; done' <"$work/files"
}

check_files() {
  : >"$work/file-states"
  [ -s "$work/files" ] || return 0
  readable '' >"$work/readable" || true
  if grep -q no "$work/readable" && has_group adm; then # on Debian and Ubuntu this group is there to read logs
    readable adm >"$work/readable-adm" || true
    if [ "$(grep -c yes "$work/readable-adm")" -gt "$(grep -c yes "$work/readable")" ]; then
      mv "$work/readable-adm" "$work/readable"
      file_groups=adm
    fi
  fi
  n=0
  while IFS= read -r pattern; do
    n=$((n + 1))
    if ! exists "$pattern"; then
      state=missing
      say "No such file yet: $pattern. It is read as soon as there is one."
    elif [ "$(sed -n "${n}p" "$work/readable")" = yes ]; then
      state=ok
      say "Collecting $pattern."
    else
      state=denied
      say "Not allowed to read $pattern. Other users have to be able to read it, or on Debian and Ubuntu the group adm."
    fi
    printf 'file=%s %s\n' "$state" "$pattern" >>"$work/file-states"
  done <"$work/files"
}

# exists <pattern>: whether there is any such file
exists() (
  IFS=
  # shellcheck disable=SC2086
  set -- $1
  for f in "$@"; do
    if [ -f "$f" ]; then exit 0; fi
  done
  exit 1
)

check_docker() {
  [ "$(plan docker)" = true ] || return 0
  docker_state=missing
  command -v docker >/dev/null 2>&1 && docker_root=$(docker info --format '{{.DockerRootDir}}' 2>/dev/null) && [ -d "$docker_root/containers" ] || {
    say "No containers: Docker is not running on this machine. Run this again when it is."
    return 0
  }
  if ! has_group docker || ! printf '%s' "$docker_root" | grep -Eq '^/[A-Za-z0-9/._-]+$'; then
    docker_state=denied
    say "The containers are not collected: there is no group docker that may use the socket of Docker."
    return 0
  fi
  docker_state=ok watch_docker=yes
  docker_logs=$(docker info --format '{{.LoggingDriver}}' 2>/dev/null || true)
  say "Collecting the containers of Docker."
  [ "$docker_logs" = json-file ] || say "Not their logs: Docker hands them to \"$docker_logs\" on this machine, not to files that can be read."
}

# The standard ports of OpenTelemetry when they are free, otherwise the same ones with a digit in front
check_apps() {
  [ "$(plan apps)" = true ] || return 0
  apps_http=$(sed -n 's/^APPS_HTTP_PORT=//p' "$SETTINGS/apps.env" 2>/dev/null || true)
  apps_grpc=$(sed -n 's/^APPS_GRPC_PORT=//p' "$SETTINGS/apps.env" 2>/dev/null || true)
  if [ -z "$apps_http" ] || [ -z "$apps_grpc" ] || ! systemctl is-active --quiet $APPS_UNIT; then
    for digit in '' 1 2; do
      apps_http=${digit}4318 apps_grpc=${digit}4317
      if ! port_taken "$apps_http" && ! port_taken "$apps_grpc"; then break; fi
      apps_http=''
    done
  fi
  if [ -z "$apps_http" ]; then
    apps_state=denied
    say "What the applications send is not taken: the ports 4318, 14318 and 24318 (or 4317, 14317 and 24317) are all in use."
    return 0
  fi
  take_apps=yes
  if command -v docker >/dev/null 2>&1; then # what host-gateway stands for in containers
    apps_docker=$(docker network inspect bridge --format '{{range .IPAM.Config}}{{.Gateway}} {{end}}' 2>/dev/null |
      tr ' ' '\n' | grep -E '^(10|172|192)(\.[0-9]{1,3}){3}$' | head -n 1 || true)
  fi
  say "Taking what applications send with OpenTelemetry, on 127.0.0.1${apps_docker:+ and, for containers, on $apps_docker}: port $apps_http (HTTP) and $apps_grpc (gRPC)."
}

# ---------- getting everything ready next to the old one ----------

# fetch <address> <sha256> <file>
fetch() {
  say "Downloading ${1##*/} ..."
  curl --fail --silent --show-error --location --retry 3 --connect-timeout 15 --max-time 900 --output "$3" "$1" 2>"$work/error" ||
    fail "the download failed: $1" "$(cat "$work/error")"
  printf '%s  %s\n' "$2" "$3" | sha256sum -c >/dev/null 2>&1 ||
    fail "the download is not the official file: $1" "Its checksum is $(sha256sum "$3" | cut -d' ' -f1), expected $2."
}

wanted_versions() { say "node_exporter $NODE_EXPORTER_VERSION $distribution $COLLECTOR_VERSION $arch"; }

get_programs() {
  distribution=otelcol-k8s
  if [ -n "$watch_docker" ]; then distribution=otelcol-contrib; fi
  mkdir -p "$work/new/bin"
  if [ "$(cat "$PROGRAMS/versions" 2>/dev/null)" = "$(wanted_versions)" ]; then
    say "The programs are already the right ones."
    collector=$PROGRAMS/bin/$distribution
    return
  fi
  eval "exporter_sum=\$NODE_EXPORTER_SHA256_$arch collector_sum=\$COLLECTOR_SHA256_${arch}_${distribution#otelcol-}"
  exporter=node_exporter-$NODE_EXPORTER_VERSION.linux-$arch
  fetch "https://github.com/prometheus/node_exporter/releases/download/v$NODE_EXPORTER_VERSION/$exporter.tar.gz" "$exporter_sum" "$work/exporter.tar.gz"
  fetch "https://github.com/open-telemetry/opentelemetry-collector-releases/releases/download/v$COLLECTOR_VERSION/${distribution}_${COLLECTOR_VERSION}_linux_$arch.tar.gz" "$collector_sum" "$work/collector.tar.gz"
  tar -xzf "$work/exporter.tar.gz" -C "$work/new/bin" --no-same-owner --strip-components=1 "$exporter/node_exporter"
  tar -xzf "$work/collector.tar.gz" -C "$work/new/bin" --no-same-owner "$distribution"
  rm -f "$work/exporter.tar.gz" "$work/collector.tar.gz"
  chmod 0755 "$work/new/bin/node_exporter" "$work/new/bin/$distribution"
  wanted_versions >"$work/new/versions"
  collector=$work/new/bin/$distribution
}

# root_device: kernels that were started without an initial RAM disk call the partition of / just /dev/root, while what is read from
# it and written to it is counted under its real name
root_device() {
  numbers=$(awk '$5 == "/" { found = $3 } END { print found }' /proc/self/mountinfo 2>/dev/null || true)
  real=$(readlink "/sys/dev/block/${numbers:-none}" 2>/dev/null || true)
  real=${real##*/}
  say "/dev/${real:-root}"
}

port_taken() {
  cat /proc/net/tcp /proc/net/tcp6 2>/dev/null |
    awk -v port=":$(printf '%04X' "$1")" '$4 == "0A" && substr($2, length($2) - 4) == port { taken = 1 } END { exit !taken }'
}

# choose_port keeps the one in use after an earlier installation
choose_port() {
  port=$(sed -n 's/^NODE_EXPORTER_PORT=//p' "$SETTINGS/port.env" 2>/dev/null || true)
  if [ -n "$port" ] && systemctl is-active --quiet $EXPORTER_UNIT; then return; fi
  port=$FIRST_PORT
  while port_taken "$port"; do
    port=$((port + 1))
    [ "$port" -lt $((FIRST_PORT + 50)) ] || fail "no free port between $FIRST_PORT and $port on 127.0.0.1"
  done
}

# fetch_settings <query> <file>: the program that will use them has to accept them; the directory it keeps data in does not exist yet
fetch_settings() {
  ask "/ingest/v1/config$1" "$work/settings/$2"
  [ "$code" = 200 ] || fail "$to did not give the settings of this machine ($code)" "Try again in a few minutes."
  sed "s|$DOCKER_STATE|$work|g; s|$APPS_STATE|$work|g; s|$STATE|$work|g" "$work/settings/$2" >"$work/trial.yaml"
  NODE_EXPORTER_PORT=$port ROOT_DEVICE=$(root_device) DOCKER_ROOT=${docker_root:-/var/lib/docker} APPS_HTTP_PORT=${apps_http:-4318} APPS_GRPC_PORT=${apps_grpc:-4317} APPS_DOCKER=${apps_docker:-127.0.0.1} ATLHYPER_TO=$to ATLHYPER_TOKEN=trial \
    "$collector" validate --config="$work/trial.yaml" >"$work/error" 2>&1 || fail "the Collector does not accept its settings" "$(cat "$work/error")"
}

write_settings() {
  mkdir -p "$work/settings"
  if [ "${logs_state:-ok}" = ok ]; then fetch_settings '' collector.yaml; else fetch_settings '?without=journal' collector.yaml; fi
  printf 'NODE_EXPORTER_PORT=%s\nROOT_DEVICE=%s\n' "$port" "$(root_device)" >"$work/settings/port.env"
  (umask 077; printf 'ATLHYPER_TO=%s\nATLHYPER_TOKEN=%s\n' "$to" "$token" >"$work/settings/connection.env")
  if [ -n "$watch_docker" ]; then
    fetch_settings '?part=docker' docker.yaml
    say "DOCKER_ROOT=$docker_root" >"$work/settings/docker.env"
    write_docker_unit
  fi
  if [ -n "$take_apps" ]; then
    fetch_settings '?part=apps' apps.yaml
    if [ -n "$apps_docker" ]; then fetch_settings '?part=apps-docker' apps-docker.yaml; fi
    printf 'APPS_HTTP_PORT=%s\nAPPS_GRPC_PORT=%s\nAPPS_DOCKER=%s\n' "$apps_http" "$apps_grpc" "$apps_docker" >"$work/settings/apps.env"
    write_apps_unit
  fi

  cat >"$work/$EXPORTER_UNIT" <<UNIT
[Unit]
Description=AtlHyper: reads the metrics of this machine (node_exporter)

[Service]
ExecStart=$PROGRAMS/bin/node_exporter --web.listen-address=127.0.0.1:$port --collector.filesystem.mount-points-exclude=^/(dev|proc|sys|var/lib/docker/.+|var/lib/kubelet/.+)(\$\$|/) --collector.filesystem.fs-types-exclude=^(autofs|binfmt_misc|bpf|cgroup2?|configfs|debugfs|devpts|devtmpfs|fusectl|hugetlbfs|iso9660|mqueue|nsfs|overlay|proc|procfs|pstore|rpc_pipefs|securityfs|selinuxfs|squashfs|sysfs|tracefs)\$\$ --collector.systemd --collector.systemd.unit-include=.+[.](service|timer) --collector.textfile.directory=$RUNS/*
User=$EXPORTER_USER
DynamicUser=yes
NoNewPrivileges=yes
CapabilityBoundingSet=
Restart=always
RestartSec=10
MemoryMax=100M
Nice=10

[Install]
WantedBy=multi-user.target
UNIT
  cat >"$work/$COLLECTOR_UNIT" <<UNIT
[Unit]
Description=AtlHyper: sends the metrics and logs of this machine (OpenTelemetry Collector)
Wants=network-online.target
After=network-online.target $EXPORTER_UNIT

[Service]
ExecStart=$PROGRAMS/bin/$distribution --config=$SETTINGS/collector.yaml
# systemd reads the file with the token as root and hands it over; the user of the service cannot open the file
EnvironmentFile=$SETTINGS/connection.env
EnvironmentFile=$SETTINGS/port.env
Environment=GOMEMLIMIT=180MiB
DynamicUser=yes
SupplementaryGroups=$journal_groups $file_groups
NoNewPrivileges=yes
CapabilityBoundingSet=
StateDirectory=${STATE##*/}
StateDirectoryMode=0700
Restart=always
RestartSec=10
MemoryMax=400M
Nice=10

[Install]
WantedBy=multi-user.target
UNIT
}

# The socket of Docker belongs to the group docker, its log files can only be read by root: this service gets the group and may
# read any file. It starts and stops together with Docker, and on its own: the metrics of the machine do not depend on it
write_docker_unit() {
  bound=''
  if systemctl cat docker.service >/dev/null 2>&1; then bound=docker.service; fi
  cat >"$work/$DOCKER_UNIT" <<UNIT
[Unit]
Description=AtlHyper: sends the containers of this machine and their logs (OpenTelemetry Collector)
Wants=network-online.target
After=network-online.target $bound
BindsTo=$bound

[Service]
ExecStart=$PROGRAMS/bin/$distribution --config=$SETTINGS/docker.yaml
EnvironmentFile=$SETTINGS/connection.env
EnvironmentFile=$SETTINGS/docker.env
Environment=GOMEMLIMIT=180MiB
DynamicUser=yes
SupplementaryGroups=docker
NoNewPrivileges=yes
AmbientCapabilities=CAP_DAC_READ_SEARCH
CapabilityBoundingSet=CAP_DAC_READ_SEARCH
SystemCallFilter=~open_by_handle_at
ProtectSystem=strict
ProtectHome=yes
StateDirectory=${DOCKER_STATE##*/}
StateDirectoryMode=0700
Restart=always
RestartSec=30
MemoryMax=400M
Nice=10

[Install]
WantedBy=multi-user.target $bound
UNIT
}

# Taking what the applications send is a service of its own: however much they send, the metrics of the machine do not wait for it
write_apps_unit() {
  cat >"$work/settings/start-apps.sh" <<'START'
# Started by systemd with the Collector as its argument. The address Docker gives to this machine is there only once Docker has
# run: without it the Collector could not start at all. So it listens on this machine alone then, and looks again in five minutes
settings=${0%/*}
if [ -z "$APPS_DOCKER" ]; then exec "$1" --config="$settings/apps.yaml"; fi
if grep -qF -- "|-- $APPS_DOCKER" /proc/net/fib_trie; then exec "$1" --config="$settings/apps-docker.yaml"; fi
exec timeout 300 "$1" --config="$settings/apps.yaml"
START
  cat >"$work/$APPS_UNIT" <<UNIT
[Unit]
Description=AtlHyper: takes what the applications on this machine send (OpenTelemetry Collector)
Wants=network-online.target
After=network-online.target docker.service

[Service]
ExecStart=/bin/sh $SETTINGS/start-apps.sh $PROGRAMS/bin/$distribution
EnvironmentFile=$SETTINGS/connection.env
EnvironmentFile=$SETTINGS/apps.env
Environment=GOMEMLIMIT=180MiB
DynamicUser=yes
NoNewPrivileges=yes
CapabilityBoundingSet=
StateDirectory=${APPS_STATE##*/}
StateDirectoryMode=0700
Restart=always
RestartSec=10
SuccessExitStatus=124
MemoryMax=400M
CPUQuota=100%
Nice=10

[Install]
WantedBy=multi-user.target
UNIT
}

write_run_command() {
  cat >"$work/atlhyper-run" <<'ATLHYPER_RUN'
@atlhyper-run.sh@
ATLHYPER_RUN
}

# ---------- from here on this machine is changed ----------

# A directory with a default ACL decides the modes of what is made in it, whatever the umask is: set all of them here.
# Nobody but root may change any of it, and only root may read the token
set_modes() {
  chmod 755 "$work/settings"
  chmod 644 "$work/settings/"* "$work/"*.service
  chmod 600 "$work/settings/connection.env"
  chmod 755 "$work/atlhyper-run"
  if [ -d "$work/new" ]; then chmod -R u=rwX,go=rX "$work/new"; fi
}

# The timers of systemd are read over the system bus, which only talks to users it can look up. It cannot look up the ones that
# systemd makes up while a service runs (DynamicUser=), so there has to be a real one. Without it systemd makes one up as well,
# and everything but the timers works
add_user() {
  ! id "$EXPORTER_USER" >/dev/null 2>&1 || return 0
  useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin \
    --comment "AtlHyper, reads the metrics of this machine" "$EXPORTER_USER" >/dev/null 2>&1 || true
}

put_in_place() {
  say "Installing the AtlHyper Agent ..."
  set_modes
  add_user
  systemctl disable --now $DOCKER_UNIT $APPS_UNIT >/dev/null 2>&1 || true # come back below when they are still chosen
  rm -f "$UNITS/$DOCKER_UNIT" "$UNITS/$APPS_UNIT"
  systemctl stop $COLLECTOR_UNIT $EXPORTER_UNIT 2>/dev/null || true
  if [ -f "$work/new/versions" ]; then
    rm -rf "$PROGRAMS"
    mv "$work/new" "$PROGRAMS"
  fi
  rm -rf "$SETTINGS"
  mv "$work/settings" "$SETTINGS"
  mv "$work/"*.service "$UNITS/"
  mkdir -p "$RUNS/root" "${RUN_COMMAND%/*}"
  chmod 755 "$RUNS" "$RUNS/root"
  mv "$work/atlhyper-run" "$RUN_COMMAND"
  # with SELinux, what was moved here keeps the label of where it was made
  if command -v restorecon >/dev/null 2>&1; then
    restorecon -R "$PROGRAMS" "$SETTINGS" "$RUNS" "$RUN_COMMAND" "$UNITS/"atlhyper-machine-*.service 2>/dev/null || true
  fi
  systemctl daemon-reload
  installed="$EXPORTER_UNIT $COLLECTOR_UNIT"
  if [ -n "$watch_docker" ]; then
    installed="$installed $DOCKER_UNIT"
  else
    rm -rf "$DOCKER_STATE" "${DOCKER_STATE%/*}/private/${DOCKER_STATE##*/}"
  fi
  if [ -n "$take_apps" ]; then
    installed="$installed $APPS_UNIT"
  else
    rm -rf "$APPS_STATE" "${APPS_STATE%/*}/private/${APPS_STATE##*/}"
  fi
  # shellcheck disable=SC2086
  systemctl enable --quiet $installed
  # shellcheck disable=SC2086
  systemctl restart $installed
}

check_timers() {
  timers_state='' tries=0
  while [ $tries -lt 10 ]; do
    tries=$((tries + 1))
    sleep 1
    curl --silent --globoff --noproxy 127.0.0.1 --max-time 5 --output "$work/timers" "http://127.0.0.1:$port/metrics?collect[]=systemd" 2>/dev/null || continue
    timers_state=ok
    grep -q '^node_scrape_collector_success{collector="systemd"} 1' "$work/timers" || {
      timers_state=denied
      say "The timers of systemd are not collected: the system bus of this machine does not let node_exporter ask for them."
    }
    return 0
  done
}

# check_apps_port sends it nothing at all, which it has to accept
check_apps_port() {
  [ -n "$take_apps" ] || return 0
  apps_state=denied tries=0
  while [ $tries -lt 15 ]; do
    tries=$((tries + 1))
    sleep 1
    if curl --silent --fail --noproxy 127.0.0.1 --max-time 5 --output /dev/null --header 'Content-Type: application/json' --data '{}' \
      "http://127.0.0.1:$apps_http/v1/traces" 2>/dev/null; then
      apps_state=ok
      break
    fi
  done
  if [ $apps_state != ok ]; then
    say "What the applications send is not taken: nothing listens on 127.0.0.1:$apps_http. The reason is in: journalctl -u $APPS_UNIT"
    return 0
  fi
  if [ -n "$apps_docker" ] && command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q '^Status: active'; then
    say "Note: the firewall ufw is on and may keep containers from reaching $apps_docker. This lets them:"
    say "  sudo ufw allow proto tcp from 172.16.0.0/12 to $apps_docker port $apps_grpc,$apps_http"
  fi
}

# tell_installed: so that the web UI can say what is collected here and what cannot be read
tell_installed() {
  {
    say "revision=$(plan revision)"
    say "timers=$timers_state"
    say "logs=$logs_state"
    say "docker=$docker_state"
    say "docker_logs=$docker_logs"
    say "apps=$apps_state"
    if [ "$apps_state" = ok ]; then printf 'apps_http=%s\napps_grpc=%s\napps_docker=%s\n' "$apps_http" "$apps_grpc" "$apps_docker"; fi
    cat "$work/file-states"
  } >"$work/report"
  curl --silent --fail --max-time 20 --header "@$work/authorization" --header 'Content-Type: text/plain' --data-binary "@$work/report" \
    --output /dev/null "$to/ingest/v1/installed" 2>/dev/null || say "Note: AtlHyper could not be told what is collected here. Everything else works."
}

wait_for_first() {
  say "Waiting for the first metrics to arrive ..."
  tries=0
  while [ $tries -lt 30 ]; do
    sleep 3
    tries=$((tries + 1))
    curl --silent --max-time 10 --header "@$work/authorization" --output "$work/status" "$to/ingest/v1/status" 2>/dev/null || continue
    received=$(sed -n 's/^received=//p' "$work/status")
    if [ -n "$received" ] && [ "$received" != never ] && [ "$received" != "$before" ]; then
      say ""
      say "Done: the AtlHyper Agent is installed, \"$name\" is sending its metrics. Remove it again with: sudo sh $0 --remove"
      if [ "$apps_state" = ok ]; then
        say "Applications on this machine send to  OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:$apps_http"
        [ -z "$apps_docker" ] || say "Applications in containers send to    OTEL_EXPORTER_OTLP_ENDPOINT=http://$apps_docker:$apps_http"
      fi
      return
    fi
  done
  printf '\nInstalled and running, but nothing has arrived within 90 seconds. The last messages:\n' >&2
  journalctl --unit=$COLLECTOR_UNIT --unit=$EXPORTER_UNIT --lines=15 --no-pager --output=cat >&2 || true
  exit 1
}

# ---------- removing ----------

# in_use lists the files in which scripts are started through atlhyper-run
in_use() {
  grep -rlsIw atlhyper-run /etc/crontab /etc/anacrontab /etc/cron.d /etc/cron.hourly /etc/cron.daily /etc/cron.weekly /etc/cron.monthly \
    /var/spool/cron "$UNITS" || true
}

# Without atlhyper-run the scripts started through it would silently stop running, so it stays until nothing uses it
remove_run_command() {
  [ -e "$RUN_COMMAND" ] || return 0
  files=$(in_use)
  if [ -z "$files" ]; then
    rm -f "$RUN_COMMAND"
    return
  fi
  say ""
  say "Kept: $RUN_COMMAND. The scripts in these files are started through it and would not run without it:"
  for file in $files; do say "  $file"; done
  say "It only runs them now and notes nothing. Take \"$RUN_COMMAND <name> --\" out of those lines, then run this again."
}

remove_everything() {
  if [ ! -e "$PROGRAMS" ] && [ ! -e "$SETTINGS" ] && [ ! -e "$UNITS/$COLLECTOR_UNIT" ]; then
    if [ ! -e "$RUN_COMMAND" ]; then say "Nothing of it is installed on this machine."; else remove_run_command; fi
    return
  fi
  for unit in $ALL_UNITS; do
    systemctl disable --now "$unit" >/dev/null 2>&1 || true
    rm -f "${UNITS:?}/$unit"
  done
  rm -rf "$PROGRAMS" "$SETTINGS" "$RUNS"
  for state in "$STATE" "$DOCKER_STATE" "$APPS_STATE"; do rm -rf "$state" "${state%/*}/private/${state##*/}"; done
  systemctl daemon-reload
  for unit in $ALL_UNITS; do systemctl reset-failed "$unit" >/dev/null 2>&1 || true; done
  userdel "$EXPORTER_USER" >/dev/null 2>&1 || true
  groupdel "$EXPORTER_USER" >/dev/null 2>&1 || true # where removing a user leaves its group
  say "Removed the AtlHyper Agent: its programs, their settings, and what had not been sent yet."
  say "Only what this script had installed. A node_exporter or Collector that was here on its own is as it was."
  say "The machine stays in the list of AtlHyper until it is removed there as well."
  remove_run_command
}

main() {
  parse_arguments "$@"
  check_system
  if [ -n "$remove" ]; then
    remove_everything
    return
  fi
  check_arguments
  check_tools
  work=$(mktemp -d "$PROGRAMS.XXXXXX")
  trap 'rm -rf "$work"' EXIT
  trap 'exit 130' INT TERM
  check_connection
  read_plan
  check_space
  choose_port
  get_programs
  write_settings
  write_run_command
  put_in_place
  check_timers
  check_apps_port
  tell_installed
  wait_for_first
}

main "$@"
