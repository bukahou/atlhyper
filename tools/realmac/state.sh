#!/bin/sh
# 装的那一步没有过时，看这台 Mac 上现在怎样。令牌不打出来
set -u
show() { printf '\n==== %s\n' "$*"; "$@" 2>&1 | sed 's/atlm_[A-Za-z0-9_-]*/<token>/g' | tail -n 80; }
show sudo ls -leR /opt/atlhyper-machine /etc/atlhyper-machine /var/db/atlhyper-machine /var/db/atlhyper-machine-run /var/log/atlhyper-machine /Library/LaunchDaemons
for file in /opt/atlhyper-machine/trying /opt/atlhyper-machine/outcome /var/db/atlhyper-machine-run/report /var/log/atlhyper-machine/update.log /var/log/atlhyper-machine/agent.log; do show sudo tail -n 60 "$file"; done
for job in agent update; do show sudo launchctl print "system/atlhyper-machine-$job"; done
show dscl . -read /Users/_atlhyper
show ps -axo user,pid,ppid,nice,rss,etime,command
