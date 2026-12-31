# macOS: the same steps as above, with what that system has for them. Only commands that come with macOS are used. The service is run
# by launchd, which has no way to hand over the token without showing it to every user, so the Agent reads the file itself
PATH=/usr/bin:/bin:/usr/sbin:/sbin
SYSTEM=darwin
KIND=Macs
VERSION=@version-darwin@ # the one for Macs has a version of its own
AGENT_SHA256_arm64=@sha256-darwin-arm64@
STATE=/var/db/atlhyper-machine       # what has not been sent yet, and how far the log files were read
RUNTIME=/var/db/atlhyper-machine-run # where the Agent says what it can read here
LOGS=/var/log/atlhyper-machine       # what the Agent itself has to say; it keeps that file small
DAEMONS=/Library/LaunchDaemons
AGENT_USER=_atlhyper # a system user that owns nothing and cannot log in
AGENT_JOB=atlhyper-machine-agent
UPDATE_JOB=atlhyper-machine-update # replaces the program; looks twice a minute whether there is something to do
NEEDED_DOCKER_MB=0 NEEDED_APPS_MB=0
OTHERS_READ="Other users have to be able to read it, and it must not have a second name (a hard link). In Documents, Desktop, Downloads and on external disks macOS keeps programs out until they are allowed in, and again after every update: System Settings, Privacy & Security, Full Disk Access, add $PROGRAMS/bin/atlhyper-agent. Easier is a log file in another place, such as /Users/Shared."

check_system() {
  [ "$(id -u)" = 0 ] || fail "root is needed" "Run it with sudo."
  # asked this way it is also right in a terminal that runs as an Intel program
  [ "$(sysctl -n hw.optional.arm64 2>/dev/null)" = 1 ] || fail "this Mac has an Intel processor; only Macs with Apple silicon are supported"
  version=$(sw_vers -productVersion)
  [ "${version%%.*}" -ge 13 ] || fail "macOS $version is too old; 13 or newer is needed"
}

check_tools() {
  arch=arm64
  mkdir -p "${PROGRAMS%/*}"
}

sha256sum() { shasum -a 256 "$@"; }

free_mb() { df -k "${PROGRAMS%/*}" | awk 'NR == 2 { print int($4 / 1024) }'; }

# There is nothing to give: no group of macOS lets a program read more log files and nothing else
give_permissions() { granted=''; }

docker_address() { :; }

write_unit() {
  cat >"$work/$AGENT_JOB.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- AtlHyper Agent: sends the metrics and the chosen log files of this Mac. Its token is not in here, every user can read this -->
<plist version="1.0">
<dict>
  <key>Label</key><string>$AGENT_JOB</string>
  <key>ProgramArguments</key><array><string>$PROGRAMS/bin/atlhyper-agent</string><string>machine</string></array>
  <key>UserName</key><string>$AGENT_USER</string>
  <key>GroupName</key><string>$AGENT_USER</string>
  <key>EnvironmentVariables</key><dict><key>GOMEMLIMIT</key><string>120MiB</string></dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>10</integer>
  <key>ExitTimeOut</key><integer>90</integer>
  <key>Nice</key><integer>10</integer>
  <key>StandardOutPath</key><string>$LOGS/agent.log</string>
  <key>StandardErrorPath</key><string>$LOGS/agent.log</string>
</dict>
</plist>
PLIST
}

# The service that replaces the program is root: it writes where only root may. It takes no arguments and no settings
write_update_units() {
  [ "$updates" = ready ] || return 0
  cat >"$work/$UPDATE_JOB.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- AtlHyper Agent: replaces its program with a newer one that is signed, when there is one, and after a start that interrupted it -->
<plist version="1.0">
<dict>
  <key>Label</key><string>$UPDATE_JOB</string>
  <key>ProgramArguments</key><array>
    <string>/bin/sh</string><string>-c</string>
    <string>[ -e $RUNTIME/update-request ] || [ -e $PROGRAMS/trying ] || exit 0; exec $PROGRAMS/bin/atlhyper-agent replace</string>
  </array>
  <key>EnvironmentVariables</key><dict><key>GOMEMLIMIT</key><string>120MiB</string></dict>
  <key>RunAtLoad</key><true/>
  <key>StartInterval</key><integer>30</integer>
  <key>StandardOutPath</key><string>$LOGS/update.log</string>
  <key>StandardErrorPath</key><string>$LOGS/update.log</string>
</dict>
</plist>
PLIST
}

write_run_command() { :; }

# Nobody but root may change any of it, and only root and the service may read the token
set_modes() {
  chmod -R -N "$work"
  chown -R root:wheel "$work/settings" "$work/$AGENT_JOB.plist"
  chmod 755 "$work/settings"
  chmod 644 "$work/settings/"* "$work/$AGENT_JOB.plist"
  if [ "$updates" = ready ]; then
    chown root:wheel "$work/$UPDATE_JOB.plist"
    chmod 644 "$work/$UPDATE_JOB.plist"
  fi
  chown "root:$AGENT_USER" "$work/settings/connection.env"
  chmod 640 "$work/settings/connection.env"
  if [ -d "$work/new" ]; then
    chown -R root:wheel "$work/new"
    chmod -R u=rwX,go=rX "$work/new"
  fi
}

# free_number finds one that neither a user nor a group has, counted down from 499: macOS does not show users below 500 as people,
# and gives its own the lower ones
free_number() {
  number=499
  { dscl . -list /Users UniqueID; dscl . -list /Groups PrimaryGroupID; } | awk '{ print $NF }' >"$work/numbers"
  while grep -qx "$number" "$work/numbers"; do number=$((number - 1)); done
  say "$number"
}

add_user() {
  number=$(dscl . -read "/Users/$AGENT_USER" UniqueID 2>/dev/null | awk '{ print $2 }')
  [ -n "$number" ] || number=$(free_number)
  {
    dscl . -create "/Groups/$AGENT_USER" &&
      dscl . -create "/Groups/$AGENT_USER" PrimaryGroupID "$number" &&
      dscl . -create "/Groups/$AGENT_USER" Password '*' &&
      dscl . -create "/Users/$AGENT_USER" &&
      dscl . -create "/Users/$AGENT_USER" IsHidden 1 &&
      dscl . -create "/Users/$AGENT_USER" RealName "AtlHyper, reads the metrics of this Mac" &&
      dscl . -create "/Users/$AGENT_USER" UserShell /usr/bin/false &&
      dscl . -create "/Users/$AGENT_USER" NFSHomeDirectory /var/empty &&
      dscl . -create "/Users/$AGENT_USER" Password '*' &&
      dscl . -create "/Users/$AGENT_USER" PrimaryGroupID "$number" &&
      dscl . -create "/Users/$AGENT_USER" UniqueID "$number"
  } 2>"$work/error" || fail "the user $AGENT_USER of the service cannot be made" "$(cat "$work/error")" \
    "If macOS asked whether this program may administer the computer, allow it and run this again."
  # it may still remember that there was no such user a moment ago
  : >"$work/owned"
  tries=0
  until chown "$AGENT_USER:$AGENT_USER" "$work/owned" 2>"$work/error"; do
    tries=$((tries + 1))
    [ $tries -le 20 ] || fail "the user $AGENT_USER was made, but macOS does not find it" "$(cat "$work/error")"
    dscacheutil -flushcache || true
    sleep 1
  done
}

# stop_job <name>: does not wait, see wait_until_stopped
stop_job() {
  launchctl bootout "system/$1" >/dev/null 2>&1 || true
  rm -f "${DAEMONS:?}/${1:?}.plist"
}

# wait_until_stopped: the Agent finishes what it is just sending. The rest stays on disk. Only the Agent is waited for: macOS starts
# programs of its own for every user, and those stay
wait_until_stopped() {
  tries=0
  while pgrep -u "$AGENT_USER" -x atlhyper-agent >/dev/null 2>&1 || pgrep -f "^$PROGRAMS/bin/atlhyper-agent replace" >/dev/null 2>&1; do
    tries=$((tries + 1))
    if [ $tries -gt 100 ]; then pkill -KILL -u "$AGENT_USER" || true; fi
    [ $tries -le 110 ] || fail "the Agent that was here before does not stop"
    sleep 1
  done
}

# start_job <name>: launchd needs a moment before it takes one that it has just let go of
start_job() {
  tries=0
  until launchctl bootstrap system "$DAEMONS/$1.plist" 2>"$work/error"; do
    tries=$((tries + 1))
    if [ $tries = 5 ]; then launchctl enable "system/$1" || true; fi # someone had turned it off
    [ $tries -lt 15 ] || fail "launchd does not start $1" "$(cat "$work/error")" \
      "Is atlhyper-agent turned off in System Settings, General, Login Items & Extensions, Allow in the Background?"
    sleep 2
  done
}

# What is in $STATE belongs to the service: only the directory itself is given to it, never what it may have put there
make_directories() {
  rm -rf "${RUNTIME:?}"
  mkdir -p "$STATE" "$RUNTIME" "$LOGS"
  chown "$AGENT_USER:$AGENT_USER" "$STATE" "$RUNTIME"
  chmod 700 "$STATE"
  chown root:wheel "$LOGS"
  chmod 755 "$RUNTIME" "$LOGS"
  : >>"$LOGS/agent.log"
  chown "$AGENT_USER:admin" "$LOGS/agent.log"
  chmod 640 "$LOGS/agent.log"
}

put_in_place() {
  say "Installing the AtlHyper Agent ..."
  add_user
  set_modes
  stop_job $UPDATE_JOB
  stop_job $AGENT_JOB
  wait_until_stopped
  before=$(received_last)
  rm -f "${PROGRAMS:?}/trying" "${PROGRAMS:?}/bin/atlhyper-agent.next" "${PROGRAMS:?}/bin/atlhyper-agent.previous"
  if [ -f "$work/new/versions" ]; then
    rm -rf "${PROGRAMS:?}"
    mv "$work/new" "$PROGRAMS"
  fi
  rm -rf "${SETTINGS:?}"
  mv "$work/settings" "$SETTINGS"
  make_directories
  mv "$work/$AGENT_JOB.plist" "$DAEMONS/"
  start_job $AGENT_JOB
  if [ "$updates" = ready ]; then
    mv "$work/$UPDATE_JOB.plist" "$DAEMONS/"
    start_job $UPDATE_JOB
  fi
  say "macOS may tell you that atlhyper-agent was added to what runs in the background: that is this."
}

say_what_this_system_lacks() {
  say "This is a Mac: its metrics and the log files that were chosen are collected. The system log, scripts, containers and what applications send are not."
}

last_messages() { tail -n 15 "$LOGS/agent.log" >&2 || true; }

# macOS may refuse to remove a user, depending on what this was started from
remove_user() {
  dscl . -read "/Users/$AGENT_USER" UniqueID >/dev/null 2>&1 || dscl . -read "/Groups/$AGENT_USER" PrimaryGroupID >/dev/null 2>&1 || return 0
  # what macOS starts and makes for every user that runs something
  launchctl bootout "user/$(id -u "$AGENT_USER")" >/dev/null 2>&1 || true
  pkill -KILL -u "$AGENT_USER" || true
  find /private/var/folders -mindepth 2 -maxdepth 2 -user "$AGENT_USER" -exec rm -rf {} + 2>/dev/null || true
  reason=$(dscl . -delete "/Users/$AGENT_USER" 2>&1) || true
  if dscl . -read "/Users/$AGENT_USER" UniqueID >/dev/null 2>&1; then
    printf '\nRemoved, except for the user %s: macOS did not allow it (%s).\n' "$AGENT_USER" "$reason" >&2
    printf '  It cannot log in and nothing runs as it. To remove it as well, allow full disk access to what you run this from, then run this again:\n' >&2
    printf '  a terminal: System Settings, Privacy & Security, Full Disk Access\n' >&2
    printf '  over ssh: System Settings, General, Sharing, Remote Login, Allow full disk access for remote users\n' >&2
    exit 1
  fi
  dscl . -delete "/Groups/$AGENT_USER" 2>/dev/null || true
}

remove_everything() {
  if [ ! -e "$PROGRAMS" ] && [ ! -e "$SETTINGS" ] && [ ! -e "$STATE" ] && [ ! -e "$DAEMONS/$AGENT_JOB.plist" ]; then
    id "$AGENT_USER" >/dev/null 2>&1 || { say "Nothing of it is installed on this machine."; return 0; }
  fi
  stop_job $UPDATE_JOB
  stop_job $AGENT_JOB
  wait_until_stopped
  rm -rf "${PROGRAMS:?}" "${SETTINGS:?}" "${STATE:?}" "${RUNTIME:?}" "${LOGS:?}"
  rm -f /Library/Logs/DiagnosticReports/atlhyper-agent*
  say "Removed the AtlHyper Agent: its program, its settings, and what had not been sent yet."
  say "The machine stays in the list of AtlHyper until it is removed there as well."
  remove_user
}
