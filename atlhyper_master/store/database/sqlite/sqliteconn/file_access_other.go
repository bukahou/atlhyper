//go:build !linux && !darwin

package sqliteconn

import "io/fs"

// FileOwner 这个平台上不看属主
func FileOwner(fs.FileInfo) (uid, gid int, ok bool) { return 0, 0, false }

// writableByUs 这个平台上不判断
func writableByUs(string) bool { return true }
