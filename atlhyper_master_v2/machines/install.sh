#!/bin/sh
# Installs the AtlHyper Agent on this machine. It sends to AtlHyper: the metrics of the machine, which of its scripts ran, and what
# was chosen in the web UI of logs, containers and what the applications on it report.
#
#   install:                                    sudo sh atlhyper-machine.sh --to https://atlhyper.example.com --token atlm_...
#   run it again, checked, once it is there:    sudo /opt/atlhyper-machine/bin/atlhyper-agent update
#   the same without the check:                 sudo sh atlhyper-machine.sh --update
#   remove everything again:                    sudo sh atlhyper-machine.sh --remove
#   without updates from the web UI:            add --no-remote-updates to one of the first three; --remote-updates allows them again
#
# The Agent is one program, run as one systemd service under a user of its own. It is downloaded from AtlHyper, from the address
# above. It asks AtlHyper once a minute what to collect, sends everything there, and keeps on disk what cannot be sent. Nothing is
# opened to the outside.
#
# What the service is allowed to do depends on what was chosen, see give_permissions below. It has no privileges at all, unless
# containers were chosen: using the socket of Docker and reading its log files is as much as root may do.
#
# It reads the log files that were chosen when this script ran, and no others, whatever AtlHyper asks for later. They are written
# down in /etc/atlhyper-machine/files, which only root can change. To have one more file read, run this script again; to have one
# less read, changing it in the web UI is enough. The system log and the logs of containers are read when they were chosen.
#
# That service cannot replace its own program. When an administrator updates the machine in the web UI, it downloads the newer
# program, and a second service, which is root and otherwise not running, puts it in place. That one trusts nobody but the signature:
# it takes no commands and no addresses, only a newer program that the AtlHyper project has signed, and goes back to the one before
# when the new one does not work. AtlHyper cannot make this machine run anything else, whoever controls it.
#
# Only root may ask a disk how it is (SMART): how much of its life is used, sectors that cannot be read. A third service does it once
# an hour and ends. It can open the disks for reading only, has no network and takes no commands, does not wake a disk that sleeps,
# and leaves out the serial numbers. To stop it: systemctl disable --now atlhyper-machine-disks.timer
#
# This script comes from AtlHyper as well, and runs as root. "atlhyper-agent update" gets it, checks the signature of the AtlHyper
# project, and runs it only when that is right. Downloading it yourself, as the first time, checks nothing: whoever controls AtlHyper
# at that moment controls this machine.
#
# A small command, atlhyper-run, notes the runs of scripts started by cron. Everything is in the places below, under names of its
# own: a node_exporter or a Collector that is on this machine already is neither used nor touched, not when removing either.
#
# On a Mac with Apple silicon (macOS 13 or newer) it is the same, except that launchd runs the services, and that only the metrics and
# the chosen log files are collected. Where things are there, and what is done differently, is in one part near the end.
set -eu
umask 022

PROGRAMS=/opt/atlhyper-machine
SETTINGS=/etc/atlhyper-machine
STATE=/var/lib/atlhyper-machine # what has not been sent yet, and how far the logs were read; the same for Docker and the applications
DOCKER_STATE=/var/lib/atlhyper-machine-docker
APPS_STATE=/var/lib/atlhyper-machine-apps
RUNTIME=/run/atlhyper-machine # where the Agent says what it can read here
RUNS=/var/lib/atlhyper-machine-runs # what atlhyper-run notes, one directory per user
RUN_COMMAND=/usr/local/bin/atlhyper-run
UNITS=/etc/systemd/system
AGENT_USER=atlhyper-machine # a system user that owns nothing and cannot log in
AGENT_UNIT=atlhyper-machine-agent.service
UPDATE_UNIT=atlhyper-machine-update.service # replaces the program; started by the next one, when there is something to do
UPDATE_PATH=atlhyper-machine-update.path
DISKS_UNIT=atlhyper-machine-disks.service # reads the health of the disks and ends; started every hour by the next one
DISKS_TIMER=atlhyper-machine-disks.timer
DISKS_STATE=/var/lib/atlhyper-machine-disks # what it read last
# Before there was one program, the Agent was made of these services. They are replaced; what they had not sent yet is taken over
OLD_UNITS="atlhyper-machine-apps.service atlhyper-machine-docker.service atlhyper-machine-collector.service atlhyper-machine-node-exporter.service"

# The program this AtlHyper has for machines, and the checksums of its downloads
VERSION=@version@
AGENT_SHA256_amd64=@sha256-linux-amd64@
AGENT_SHA256_arm64=@sha256-linux-arm64@
SYSTEM=linux
KIND='' # what else to call the machines it is for; empty: by their processor

NEEDED_MB=800        # the program, two more copies while it is replaced, and up to 300 MB that has not been sent
NEEDED_DOCKER_MB=400 # more with containers
NEEDED_APPS_MB=200   # more with applications

OTHERS_READ="Other users have to be able to read it, or on Debian and Ubuntu the group adm."

to='' token='' update='' remove='' updates='' work=''
script=${ATLHYPER_SCRIPT:-$0} # what the user started; see use_latest_script

say() { printf '%s\n' "$*"; }

fail() {
  printf '\nNot installed: %s\n' "$1" >&2
  shift
  for line in "$@"; do printf '  %s\n' "$line" >&2; done
  exit 1
}

usage() { sed -n '2,39s/^# \{0,1\}//p' "$0"; }

parse_arguments() {
  while [ $# -gt 0 ]; do
    case $1 in
      --to) [ $# -ge 2 ] || fail "--to needs an address"; to=$2; shift ;;
      --token) [ $# -ge 2 ] || fail "--token needs a token"; token=$2; shift ;;
      --update) update=yes ;;
      --remove) remove=yes ;;
      --remote-updates) updates=ready ;;
      --no-remote-updates) updates=off ;;
      -h | --help) usage; exit 0 ;;
      *) fail "unknown option $1" "See: sh $script --help" ;;
    esac
    shift
  done
}

# ---------- before anything is changed ----------

check_system() {
  [ "$(uname -s)" = Linux ] || fail "this is $(uname -s); only Linux and macOS are supported"
  [ -d /run/systemd/system ] || fail "this system does not run systemd" \
    "Systems without it (Alpine, most containers) are not supported."
  [ "$(id -u)" = 0 ] || fail "root is needed" "Run it with sudo."
}

check_tools() {
  missing=''
  for tool in awk cat curl cut df grep gzip head mktemp sed sha256sum systemctl tr uname; do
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

free_mb() { df -Pm "${PROGRAMS%/*}" | awk 'NR == 2 { print $4 }'; }

check_space() {
  needed=$NEEDED_MB
  if [ "$(plan docker)" = true ]; then needed=$((needed + NEEDED_DOCKER_MB)); fi
  if [ "$(plan apps)" = true ]; then needed=$((needed + NEEDED_APPS_MB)); fi
  free=$(free_mb)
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

# use_latest_script: this copy may have been downloaded long ago. It would ask for a program that AtlHyper does not have any more
use_latest_script() {
  [ -z "${ATLHYPER_SCRIPT:-}" ] && [ -r "$0" ] || return 0
  ask /machines/install.sh "$work/latest.sh"
  [ "$code" = 200 ] && grep -q "^AGENT_UNIT=$AGENT_UNIT\$" "$work/latest.sh" || return 0
  [ "$(sha256sum <"$0")" != "$(sha256sum <"$work/latest.sh")" ] || return 0
  say "This copy of the script is not the one $to has now; using that one."
  result=0
  ATLHYPER_SCRIPT=$0 sh "$work/latest.sh" "$@" || result=$?
  exit $result
}

check_connection() {
  say "Asking $to ..."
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
    tries=$((tries + 1)) # it asks for data all the time; right after a restart of AtlHyper it takes a moment
    [ $tries -ne 1 ] || say "Connected, but the Station of this machine's cluster is not there yet. After a restart of AtlHyper that takes a moment; waiting up to two minutes ..."
    [ $tries -lt 40 ] || fail "the Station of this machine's cluster is not taking in data" \
      "It is not connected to AtlHyper, runs an older version, or was installed without telemetry." \
      "The page \"Environment\" of that cluster says which."
    sleep 3
  done
  name=$(sed -n 's/^machine=//p' "$work/status")
  say "Connected. This machine is \"$name\" there."
  case $to in http://*) say "Note: $to is not encrypted: the token and what is sent can be read on the way." ;; esac
}

# ---------- what to collect, and what the service has to be allowed for it ----------

plan() { sed -n "s/^$1=//p" "$work/plan"; }

read_plan() {
  ask /ingest/v1/plan "$work/plan"
  [ "$code" = 200 ] || fail "$to did not say what to collect on this machine ($code)" "Try again in a few minutes."
  plan file >"$work/files"
}

# named_files writes down which log files may be read from now on, and where links among them lead to right now
named_files() {
  program=$work/new/bin/atlhyper-agent
  [ -x "$program" ] || program=$PROGRAMS/bin/atlhyper-agent
  "$program" named-files <"$work/files" >"$work/named-files" 2>"$work/error" ||
    fail "the list of log files that may be read cannot be written" "$(cat "$work/error")"
  [ -s "$work/named-files" ] || return 0
  say "These log files may be read from now on, and no others. To add one later, run this again:"
  sed -n 's/^file=/  /p; s/^link=/    this is a link; read are files in /p' "$work/named-files"
}

has_group() { grep -q "^$1:" /etc/group; }

# give_permissions decides which groups and which privilege the service gets. What was not chosen gets nothing
give_permissions() {
  granted='' groups='' privilege=''
  # The system log may be read by the group systemd-journal
  if [ "$(plan logs)" != off ] && has_group systemd-journal; then
    granted=journal groups=systemd-journal
  fi
  # The socket of Docker belongs to the group docker. Its log files can only be read by root: the service gets the one privilege of
  # reading any file (CAP_DAC_READ_SEARCH). The group alone is already as much as root may do
  if [ "$(plan docker)" = true ] && has_group docker; then
    granted=${granted:+$granted,}docker groups="$groups docker" privilege=CAP_DAC_READ_SEARCH
  fi
  # On Debian and Ubuntu the group adm is there to read logs; only when that helps with the files that were chosen
  if [ -z "$privilege" ] && [ -s "$work/files" ] && has_group adm; then
    readable '' >"$work/readable" || true
    readable adm >"$work/readable-adm" || true
    if [ "$(grep -c yes "$work/readable-adm")" -gt "$(grep -c yes "$work/readable")" ]; then groups="$groups adm"; fi
  fi
}

# readable <groups>: for every line of $work/files whether a service with only these groups can read all the files it stands for
# With an empty IFS an unquoted variable is only expanded to file names, never split
readable() {
  # shellcheck disable=SC2016
  systemd-run --quiet --pipe --wait --property=DynamicUser=yes --property=NoNewPrivileges=yes --property=CapabilityBoundingSet= \
    --property=SupplementaryGroups="$1" /bin/sh -c \
    'IFS=; while read -r pattern; do ok=yes; for f in $pattern; do [ -d "$f" ] || [ -r "$f" ] || ok=no; done; echo $ok; done' <"$work/files" 2>/dev/null
}

# ---------- getting everything ready next to the old one ----------

wanted_version() { say "atlhyper-agent $VERSION $arch $sum"; }

get_program() {
  eval "sum=\$AGENT_SHA256_$arch"
  [ -n "$sum" ] || fail "this AtlHyper has no program for ${KIND:-$arch machines}" "It was not started from its image, which carries the program."
  if [ "$(cat "$PROGRAMS/versions" 2>/dev/null)" = "$(wanted_version)" ]; then
    say "The program is already the right one."
    return
  fi
  mkdir -p "$work/new/bin"
  address=$to/machines/atlhyper-agent-$SYSTEM-$arch.gz
  say "Downloading the program from $to ..."
  curl --fail --silent --show-error --location --retry 3 --connect-timeout 15 --max-time 900 --output "$work/program.gz" "$address" 2>"$work/error" ||
    fail "the download failed: $address" "$(cat "$work/error")"
  printf '%s  %s\n' "$sum" "$work/program.gz" | sha256sum -c >/dev/null 2>&1 ||
    fail "what was downloaded is not the program: $address" "Its checksum is $(sha256sum "$work/program.gz" | cut -d' ' -f1), expected $sum."
  gzip -dc "$work/program.gz" >"$work/new/bin/atlhyper-agent"
  chmod 0755 "$work/new/bin/atlhyper-agent"
  "$work/new/bin/atlhyper-agent" version >"$work/error" 2>&1 || fail "the program does not run on this machine" "$(cat "$work/error")"
  wanted_version >"$work/new/versions"
}

# The applications on this machine send to these two ports already: they stay the same
port_before() {
  cat "$SETTINGS/apps.env" "$SETTINGS/agent.env" 2>/dev/null | sed -n "s/^$1=[0-9][0-9]*\$/&/p" | head -n 1 || true
}

# What host-gateway stands for in containers. The Agent finds it on its own unless the bridge of Docker was given another name
docker_address() {
  command -v docker >/dev/null 2>&1 || return 0
  docker network inspect bridge --format '{{range .IPAM.Config}}{{.Gateway}} {{end}}' 2>/dev/null |
    tr ' ' '\n' | grep -E '^(10|172|192)(\.[0-9]{1,3}){3}$' | head -n 1 | sed 's/^/APPS_DOCKER=/' || true
}

# decide_updates: what was said this time, or else what was said before; allowed unless it was turned off
decide_updates() {
  if [ -z "$updates" ] && grep -qx 'ATLHYPER_UPDATES=off' "$SETTINGS/agent.env" 2>/dev/null; then updates=off; fi
  updates=${updates:-ready}
}

write_settings() {
  mkdir -p "$work/settings"
  (umask 077; printf 'ATLHYPER_TO=%s\nATLHYPER_TOKEN=%s\n' "$to" "$token" >"$work/settings/connection.env")
  {
    say "ATLHYPER_GRANTED_FOR=$(plan revision | head -n 1 | tr -dc 0-9a-f)" # AtlHyper says it: nothing but a fingerprint gets in here
    say "ATLHYPER_GRANTED=$granted"
    say "ATLHYPER_UPDATES=$updates"
    port_before APPS_HTTP_PORT
    port_before APPS_GRPC_PORT
    docker_address
  } >"$work/settings/agent.env"
  cp "$work/named-files" "$work/settings/files"
}

# DynamicUser= also makes every file of the system read-only for the service, and hides nothing of it: the file systems have to be
# seen as they are. The user is a real one all the same, see add_user
write_unit() {
  cat >"$work/$AGENT_UNIT" <<UNIT
[Unit]
Description=AtlHyper Agent: sends the metrics and logs of this machine
Wants=network-online.target
After=network-online.target

[Service]
ExecStart=$PROGRAMS/bin/atlhyper-agent machine
# systemd reads the file with the token as root and hands it over; the user of the service cannot open the file
EnvironmentFile=$SETTINGS/connection.env
EnvironmentFile=$SETTINGS/agent.env
Environment=GOMEMLIMIT=120MiB
User=$AGENT_USER
DynamicUser=yes
SupplementaryGroups=$groups
NoNewPrivileges=yes
AmbientCapabilities=$privilege
CapabilityBoundingSet=$privilege
SystemCallFilter=~open_by_handle_at
StateDirectory=${STATE##*/} ${DOCKER_STATE##*/} ${APPS_STATE##*/}
StateDirectoryMode=0700
RuntimeDirectory=${RUNTIME##*/}
Restart=always
RestartSec=10
MemoryMax=250M
CPUQuota=100%
Nice=10

[Install]
WantedBy=multi-user.target
UNIT
}

# The service that replaces the program is root: it writes where only root may. It has no network, takes no arguments and no settings.
# It runs when the Agent asks for it, and after a start of the machine that interrupted it
write_update_units() {
  [ "$updates" = ready ] || return 0
  cat >"$work/$UPDATE_UNIT" <<UNIT
[Unit]
Description=AtlHyper Agent: replaces its program with a newer one that is signed

[Service]
Type=oneshot
ExecStart=$PROGRAMS/bin/atlhyper-agent replace
TimeoutStartSec=20min
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=$PROGRAMS -$RUNTIME
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
PrivateNetwork=yes
RestrictAddressFamilies=AF_UNIX
MemoryMax=250M
UNIT
  cat >"$work/$UPDATE_PATH" <<UNIT
[Unit]
Description=AtlHyper Agent: waits until its program has to be replaced

[Path]
PathExists=$RUNTIME/update-request
PathExists=$PROGRAMS/trying
Unit=$UPDATE_UNIT

[Install]
WantedBy=paths.target
UNIT
}

# The service that asks the disks how they are is root as well: nobody else may. It has no network, takes no settings, can open the
# disks for reading only, and writes one file, which the Agent reads. A disk that sleeps is not woken
write_disks_units() {
  cat >"$work/$DISKS_UNIT" <<UNIT
[Unit]
Description=AtlHyper Agent: reads the health of the disks (SMART) and ends

[Service]
Type=oneshot
ExecStart=$PROGRAMS/bin/atlhyper-agent disks
TimeoutStartSec=30min
NoNewPrivileges=yes
CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN
DevicePolicy=closed
DeviceAllow=block-sd r
DeviceAllow=char-nvme r
ProtectSystem=strict
StateDirectory=${DISKS_STATE##*/}
StateDirectoryMode=0755
ProtectHome=yes
PrivateTmp=yes
PrivateNetwork=yes
RestrictAddressFamilies=AF_UNIX
RestrictNamespaces=yes
ProtectKernelModules=yes
ProtectKernelTunables=yes
ProtectControlGroups=yes
SystemCallFilter=~@mount @swap @reboot @module @debug @raw-io @clock
SystemCallErrorNumber=EPERM
MemoryMax=250M
Nice=19
UNIT
  cat >"$work/$DISKS_TIMER" <<UNIT
[Unit]
Description=AtlHyper Agent: reads the health of the disks every hour

[Timer]
OnActiveSec=5
OnUnitActiveSec=1h

[Install]
WantedBy=timers.target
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
  chmod 644 "$work/settings/"* "$work/$AGENT_UNIT"
  chmod 644 "$work/$DISKS_UNIT" "$work/$DISKS_TIMER"
  if [ "$updates" = ready ]; then chmod 644 "$work/$UPDATE_UNIT" "$work/$UPDATE_PATH"; fi
  chmod 600 "$work/settings/connection.env"
  chmod 755 "$work/atlhyper-run"
  if [ -d "$work/new" ]; then chmod -R u=rwX,go=rX "$work/new"; fi
}

# The timers of systemd are read over the system bus, which only talks to users it can look up. It cannot look up the ones that
# systemd makes up while a service runs (DynamicUser=), so there has to be a real one. Without it systemd makes one up as well,
# and everything but the timers works
add_user() {
  ! id "$AGENT_USER" >/dev/null 2>&1 || return 0
  useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin \
    --comment "AtlHyper, reads the metrics of this machine" "$AGENT_USER" >/dev/null 2>&1 || true
}

# received_last: when AtlHyper last took something from this machine
received_last() {
  curl --silent --max-time 10 --header "@$work/authorization" --output "$work/status" "$to/ingest/v1/status" 2>/dev/null || return 0
  sed -n 's/^received=//p' "$work/status"
}

# stop_old_services: stopping lets them finish what they are just sending. The rest stays on disk, where the Agent finds it
stop_old_services() {
  for unit in $OLD_UNITS; do
    if [ ! -e "$UNITS/$unit" ]; then continue; fi
    systemctl disable --now "$unit" >/dev/null 2>&1 || true
    rm -f "${UNITS:?}/${unit:?}"
  done
}

# stop_updates: whatever it is doing, the program that is put in place now is the one to use
stop_updates() {
  systemctl disable --now $UPDATE_PATH >/dev/null 2>&1 || true
  systemctl stop $UPDATE_UNIT 2>/dev/null || true
  rm -f "${UNITS:?}/$UPDATE_PATH" "${UNITS:?}/$UPDATE_UNIT" "${PROGRAMS:?}/trying" "${PROGRAMS:?}/bin/atlhyper-agent.next" "${PROGRAMS:?}/bin/atlhyper-agent.previous"
}

put_in_place() {
  say "Installing the AtlHyper Agent ..."
  set_modes
  add_user
  stop_updates
  systemctl stop $DISKS_TIMER $DISKS_UNIT 2>/dev/null || true
  systemctl stop $AGENT_UNIT 2>/dev/null || true
  stop_old_services
  before=$(received_last)
  if [ -f "$work/new/versions" ]; then
    rm -rf "${PROGRAMS:?}"
    mv "$work/new" "$PROGRAMS"
  fi
  rm -rf "${SETTINGS:?}"
  mv "$work/settings" "$SETTINGS"
  mv "$work/$AGENT_UNIT" "$work/$DISKS_UNIT" "$work/$DISKS_TIMER" "$UNITS/"
  if [ "$updates" = ready ]; then mv "$work/$UPDATE_UNIT" "$work/$UPDATE_PATH" "$UNITS/"; fi
  mkdir -p "$RUNS/root" "${RUN_COMMAND%/*}" "$DISKS_STATE" # the Agent can read only what is there when it starts
  chmod 755 "$RUNS" "$RUNS/root" "$DISKS_STATE"
  mv "$work/atlhyper-run" "$RUN_COMMAND"
  # with SELinux, what was moved here keeps the label of where it was made
  if command -v restorecon >/dev/null 2>&1; then
    restorecon -R "$PROGRAMS" "$SETTINGS" "$RUNS" "$RUN_COMMAND" "$UNITS"/atlhyper-machine-* 2>/dev/null || true
  fi
  systemctl daemon-reload
  systemctl enable --quiet $AGENT_UNIT
  systemctl restart $AGENT_UNIT
  systemctl enable --quiet --now $DISKS_TIMER
  if [ "$updates" = ready ]; then systemctl enable --quiet --now $UPDATE_PATH; fi
}

# ---------- what the Agent says about this machine ----------

reported() { sed -n "s/^$1=//p" "$RUNTIME/report"; }

say_what_this_system_lacks() { :; }

say_what_is_collected() {
  tries=0
  while [ ! -s "$RUNTIME/report" ]; do
    tries=$((tries + 1))
    [ $tries -le 45 ] || return 0 # wait_for_first says what is wrong
    sleep 1
  done
  say_what_this_system_lacks
  if [ "$(reported timers)" = denied ]; then
    say "The timers of systemd are not collected: the system bus of this machine does not let the Agent ask for them."
  fi
  case $(plan logs)/$(reported logs) in
    all/ok) say "Collecting the system log, all of it." ;;
    warning/ok) say "Collecting the system log, warnings and above." ;;
    */missing) say "The system log is not collected: this machine has no journalctl." ;;
    */denied) say "The system log is not collected: the group systemd-journal cannot read it on this machine." ;;
  esac
  case $(reported docker) in
    ok)
      say "Collecting the containers of Docker."
      driver=$(reported docker_logs)
      [ "$driver" = json-file ] || say "Not their logs: Docker hands them to \"$driver\" on this machine, not to files that can be read."
      ;;
    missing) say "No containers yet: Docker is not running on this machine. They are collected as soon as it is." ;;
    denied) say "The containers are not collected: there is no group docker that may use the socket of Docker." ;;
  esac
  reported file | while read -r state file; do
    case $state in
      ok) say "Collecting $file." ;;
      missing) say "No such file yet: $file. It is read as soon as there is one." ;;
      not_allowed) say "Not read: $file. When this script ran, it was not chosen or led to another place." ;;
      denied) say "Not allowed to read $file. $OTHERS_READ" ;;
    esac
  done
  if [ "$updates" = off ]; then say "Updates from the web UI are turned off on this machine: to update it, run this again."; fi
  say_where_applications_send
}

say_where_applications_send() {
  case $(reported apps) in
    ok) ;;
    denied)
      say "What the applications send is not taken: the ports 4318, 14318 and 24318 (or 4317, 14317 and 24317) are all in use."
      return 0
      ;;
    *) return 0 ;;
  esac
  http=$(reported apps_http) grpc=$(reported apps_grpc) address=$(reported apps_docker)
  say "Taking what applications send with OpenTelemetry, on 127.0.0.1${address:+ and, for containers, on $address}: port $http (HTTP) and $grpc (gRPC)."
  say "Applications on this machine send to  OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:$http"
  [ -n "$address" ] || return 0
  say "Applications in containers send to    OTEL_EXPORTER_OTLP_ENDPOINT=http://$address:$http"
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q '^Status: active'; then
    say "Note: the firewall ufw is on and may keep containers from reaching $address. This lets them:"
    say "  sudo ufw allow proto tcp from 172.16.0.0/12 to $address port $grpc,$http"
  fi
}

last_messages() { journalctl --unit=$AGENT_UNIT --lines=15 --no-pager --output=cat >&2 || true; }

wait_for_first() {
  say "Waiting for the first metrics to arrive ..."
  tries=0
  while [ $tries -lt 30 ]; do
    sleep 3
    tries=$((tries + 1))
    received=$(received_last)
    if [ -n "$received" ] && [ "$received" != never ] && [ "$received" != "$before" ]; then
      say ""
      say "Done: the AtlHyper Agent is installed, \"$name\" is sending its metrics. Remove it again with: sudo sh $script --remove"
      return
    fi
  done
  printf '\nInstalled and running, but nothing has arrived within 90 seconds. The last messages:\n' >&2
  last_messages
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
    rm -f "${RUN_COMMAND:?}"
    return
  fi
  say ""
  say "Kept: $RUN_COMMAND. The scripts in these files are started through it and would not run without it:"
  for file in $files; do say "  $file"; done
  say "It only runs them now and notes nothing. Take \"$RUN_COMMAND <name> --\" out of those lines, then run this again."
}

remove_everything() {
  if [ ! -e "$PROGRAMS" ] && [ ! -e "$SETTINGS" ] && [ ! -e "$UNITS/$AGENT_UNIT" ]; then
    if [ ! -e "$RUN_COMMAND" ]; then say "Nothing of it is installed on this machine."; else remove_run_command; fi
    return
  fi
  for unit in $UPDATE_PATH $UPDATE_UNIT $DISKS_TIMER $DISKS_UNIT $AGENT_UNIT $OLD_UNITS; do
    systemctl disable --now "$unit" >/dev/null 2>&1 || true
    rm -f "${UNITS:?}/${unit:?}"
  done
  rm -rf "${PROGRAMS:?}" "${SETTINGS:?}" "${RUNS:?}" "${DISKS_STATE:?}"
  for state in "$STATE" "$DOCKER_STATE" "$APPS_STATE"; do rm -rf "${state:?}" "${state%/*}/private/${state##*/}"; done
  systemctl daemon-reload
  for unit in $UPDATE_PATH $UPDATE_UNIT $DISKS_TIMER $DISKS_UNIT $AGENT_UNIT $OLD_UNITS; do systemctl reset-failed "$unit" >/dev/null 2>&1 || true; done
  userdel "$AGENT_USER" >/dev/null 2>&1 || true
  groupdel "$AGENT_USER" >/dev/null 2>&1 || true # where removing a user leaves its group
  say "Removed the AtlHyper Agent: its program, its settings, and what had not been sent yet."
  say "Only what this script had installed. A node_exporter or Collector that was here on its own is as it was."
  say "The machine stays in the list of AtlHyper until it is removed there as well."
  remove_run_command
}

# ---------- macOS ----------

if [ "$(uname -s)" = Darwin ]; then
@install-mac.sh@
fi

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
  trap 'rm -rf "${work:?}"' EXIT
  trap 'exit 130' INT TERM
  (umask 077; printf 'Authorization: Bearer %s\n' "$token" >"$work/authorization")
  use_latest_script "$@"
  check_connection
  read_plan
  check_space
  get_program
  named_files
  give_permissions
  decide_updates
  write_settings
  write_unit
  write_update_units
  write_disks_units
  write_run_command
  put_in_place
  say_what_is_collected
  wait_for_first
}

main "$@"
