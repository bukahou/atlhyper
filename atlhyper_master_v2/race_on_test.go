//go:build race

package atlhyper_master_v2

// raceDetector 这一次带着竞态检测（-race）编译：慢很多，放一天以上的情形不放
const raceDetector = true
