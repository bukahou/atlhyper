#!/bin/sh
# atlhyper-run <name> -- <command> [argument ...]
#
# Runs the command and notes when it ran, how long it took and what it returned; AtlHyper shows that under <name>.
#   0 3 * * *  /usr/local/bin/atlhyper-run backup -- /opt/backup.sh
#
# The command gets the same input, output, environment and directory as without this, and its exit code is returned.
# Whatever goes wrong with the notes, the command runs. For a line with | && or > in it: <name> -- sh -c '...'
#
#   sudo atlhyper-run --allow <user>   also notes the scripts this user runs; without it only those root runs
#
# The names of the variables are odd on purpose: assigning to one that is in the environment would change what the command sees.
_ar_notes=/var/lib/atlhyper-machine-runs # one directory per user, only that user writes to it

_ar_usage() { sed -n '2,10s/^# \{0,1\}//p' "$0"; }

# _ar_safe <text>: only what the name of a file and a label can hold; different texts stay different
_ar_safe() {
  _ar_clean=$(printf '%s' "$1" | LC_ALL=C tr -c 'A-Za-z0-9._-' '_' | cut -c1-60)
  if [ "$_ar_clean" != "$1" ]; then _ar_clean=$_ar_clean-$(printf '%s' "$1" | cksum | cut -d' ' -f1); fi
  printf '%s' "$_ar_clean"
}

# _ar_allow <user>
_ar_allow() {
  [ "$(id -u)" = 0 ] || { echo "atlhyper-run: root is needed; run it with sudo" >&2; exit 1; }
  id -u "$1" >/dev/null 2>&1 || { echo "atlhyper-run: there is no user \"$1\" on this machine" >&2; exit 1; }
  [ -d "$_ar_notes" ] || { echo "atlhyper-run: this machine is not connected to AtlHyper" >&2; exit 1; }
  _ar_own=$_ar_notes/$(_ar_safe "$(id -un "$1")")
  mkdir -p "$_ar_own" && chown "$1" "$_ar_own" && chmod 755 "$_ar_own" || exit 1
  echo "The scripts of $1 are noted from now on."
}

# The functions below that touch files run in a subshell (their body is in parentheses): what they set, the command does not see.

# _ar_since_boot: seconds since the machine started; setting the clock does not move it
_ar_since_boot() (
  read -r up rest </proc/uptime
  printf '%s' "${up%%.*}"
)

# _ar_write <directory> <script> <started|finished> [metric value] ...: one file, whole or not at all
_ar_write() (
  file=$1/$2.$3 labels="script=\"$2\",user=\"${1##*/}\""
  umask 022
  shift 3
  while [ $# -gt 0 ]; do
    printf '# TYPE atlhyper_script_%s gauge\natlhyper_script_%s{%s} %s\n' "$1" "$1" "$labels" "$2" || exit 1
    shift 2
  done >"$file.$$" && chmod 644 "$file.$$" && mv -f "$file.$$" "$file.prom" && exit
  rm -f "$file.$$"
  exit 1
)

# _ar_begin <name>: writes down that it started and says where it is written, when it started and the seconds since boot then
_ar_begin() (
  exec 3>&2 </dev/null 2>/dev/null
  PATH=/usr/sbin:/usr/bin:/sbin:/bin
  [ -d "$_ar_notes" ] || exit # AtlHyper was removed from this machine
  script=$(_ar_safe "$1") user=$(id -un || id -u) began=$(date +%s)
  own=$_ar_notes/$(_ar_safe "$user")
  if _ar_write "$own" "$script" started started_timestamp_seconds "$began"; then
    printf '%s %s %s %s' "$own" "$script" "$began" "$(_ar_since_boot)"
    exit
  fi
  problem="the runs of \"$script\" are not noted: user $user may not write to $own. To allow it: sudo atlhyper-run --allow $user"
  logger -t atlhyper-run -p user.warning "$problem"
  if [ -t 3 ]; then echo "atlhyper-run: $problem" >&3; fi
)

# _ar_end <what _ar_begin said> <exit code>
_ar_end() (
  exec </dev/null >/dev/null 2>&1
  PATH=/usr/sbin:/usr/bin:/sbin:/bin
  code=$2
  # shellcheck disable=SC2086
  set -- $1
  [ $# -eq 4 ] || exit
  _ar_write "$1" "$2" finished finished_timestamp_seconds "$(date +%s)" run_start_timestamp_seconds "$3" \
    run_duration_seconds $(($(_ar_since_boot) - $4)) run_exit_code "$code"
)

# _ar_run <command> [argument ...]: sets $_ar_code
_ar_run() {
  if [ -t 0 ]; then # tried out by hand: Ctrl-C reaches the command, this waits until it has ended
    trap : INT QUIT
    "$@"
    _ar_code=$?
    return
  fi
  # Ending this ends the command. What runs in the background ignores INT and QUIT, so those are passed on as TERM
  _ar_told=''
  trap '_ar_told=1; kill -TERM "$_ar_pid" 2>/dev/null' TERM INT QUIT
  for _ar_signal in HUP USR1 USR2; do
    # shellcheck disable=SC2064
    trap "_ar_told=1; kill -$_ar_signal \"\$_ar_pid\" 2>/dev/null" "$_ar_signal"
  done
  # In the background the input would become /dev/null: hand it over under a number the caller has not opened
  _ar_free=''
  for _ar_free in 9 8 7 6 5 4 3 none; do
    (eval ": <&$_ar_free") 2>/dev/null || break
  done
  if [ "$_ar_free" != none ] && (: <&0) 2>/dev/null; then
    eval "{ \"\$@\" <&$_ar_free $_ar_free<&- & } $_ar_free<&0"
  else
    "$@" &
  fi
  _ar_pid=$!
  wait "$_ar_pid"
  _ar_code=$?
  # A signal interrupts the waiting, and the code is then the one of the signal. Ask again until none came in between,
  # also when the command has ended by now. 127: the first answer was already the one of the command
  while [ -n "$_ar_told" ]; do
    _ar_told=''
    wait "$_ar_pid" 2>/dev/null
    _ar_again=$?
    [ "$_ar_again" -eq 127 ] || _ar_code=$_ar_again
  done
}

if [ $# -eq 0 ]; then _ar_usage >&2; exit 64; fi
case $1 in
  --allow)
    if [ $# -ne 2 ]; then _ar_usage >&2; exit 64; fi
    _ar_allow "$2"
    exit
    ;;
  -h | --help)
    _ar_usage
    exit
    ;;
esac

_ar_name=''
if [ "$1" != -- ]; then _ar_name=$1; shift; fi
if [ "${1-}" = -- ]; then shift; fi
if [ $# -eq 0 ] && command -v "$_ar_name" >/dev/null 2>&1; then # the name was left out
  set -- "$_ar_name"
  _ar_name=''
fi
if [ $# -eq 0 ]; then
  echo "atlhyper-run: there is no command after the name \"$_ar_name\". It is: atlhyper-run <name> -- <command>" >&2
  exit 64
fi
if [ -z "$_ar_name" ]; then _ar_name=${1##*/}; fi
case ${1%%=*} in
  "$1" | '' | [0-9]* | *[!A-Za-z0-9_]*) ;;
  *) set -- env "$@" ;; # NAME=value before the command: in the line of cron the shell took care of it
esac

_ar_noted=$(_ar_begin "$_ar_name")
_ar_run "$@"
_ar_end "$_ar_noted" "$_ar_code"
exit "$_ar_code"
