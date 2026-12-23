//go:build race

package atlhyper_master_v2

// raceDetector 这一次带着竞态检测（-race）编译：慢几十倍，检测情形只放一部分
const raceDetector = true
