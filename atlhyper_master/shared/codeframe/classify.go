// Package codeframe 调用栈里的一帧属于谁：自己的代码、库和运行时、停住的地方。
//
// 错误合并（出错位置的堆栈）与剖析（火焰图的底色）共用这一处规则。
// 判断只看结构化的标识：函数的全名与源文件路径（G1：⛔ 不读给人看的文字）。
package codeframe

import "strings"

// Class 一帧的归属
type Class string

const (
	Own     Class = "own"     // 自己的代码
	Lib     Class = "lib"     // 标准库、运行时、第三方库
	Blocked Class = "blocked" // 停住的地方（剖析里最靠近等待函数的那一帧，由调用方按 IsWaitFunction 标）
)

// goStdTop Go 标准库的顶层包（导入路径的第一段）；第三方模块的第一段带点（github.com），不会在这里
var goStdTop = map[string]bool{
	"archive": true, "bufio": true, "builtin": true, "bytes": true, "cmp": true, "compress": true, "container": true,
	"context": true, "crypto": true, "database": true, "debug": true, "embed": true, "encoding": true, "errors": true,
	"expvar": true, "flag": true, "fmt": true, "go": true, "hash": true, "html": true, "image": true, "index": true,
	"internal": true, "io": true, "iter": true, "log": true, "maps": true, "math": true, "mime": true, "net": true,
	"os": true, "path": true, "plugin": true, "reflect": true, "regexp": true, "runtime": true, "slices": true,
	"sort": true, "strconv": true, "strings": true, "structs": true, "sync": true, "syscall": true, "testing": true,
	"text": true, "time": true, "unicode": true, "unique": true, "unsafe": true, "vendor": true, "weak": true,
}

// libPathMarks 源文件路径里出现这些片段 = 库：Go 的模块缓存与 vendor、Python 的安装目录（含标准库）、Node 的依赖目录
var libPathMarks = []string{"/pkg/mod/", "/vendor/", "/site-packages/", "/dist-packages/", "/lib/python2", "/lib/python3", "/node_modules/"}

// javaLibPrefixes JVM 的运行时、语言库与常见框架和库（类全名的前缀）。不在名单里的第三方库会算成自己的代码（宁可多标，不漏掉自己的）
var javaLibPrefixes = []string{
	"java.", "javax.", "jakarta.", "jdk.", "sun.", "com.sun.", "kotlin.", "kotlinx.", "scala.",
	"org.springframework.", "io.netty.", "org.apache.", "com.fasterxml.", "io.grpc.", "com.google.", "reactor.",
	"org.hibernate.", "io.micrometer.", "io.opentelemetry.", "okhttp3.", "okio.", "com.squareup.", "org.eclipse.jetty.",
	"io.undertow.", "org.jboss.", "io.vertx.", "io.quarkus.", "io.micronaut.", "org.slf4j.", "ch.qos.logback.",
	"com.zaxxer.hikari.", "org.postgresql.", "com.mysql.", "io.lettuce.", "redis.clients.", "org.junit.",
}

// ClassOf 一帧是自己的代码还是库。function 是函数全名（Go 为 导入路径.函数，JVM 为 类全名.方法），file 是源文件路径（可以为空）。
// 不会返回 Blocked：停住的地方要看栈的上下文（见 IsWaitFunction）
func ClassOf(function, file string) Class {
	if IsLibraryPath(file) {
		return Lib
	}
	if goStdTop[goTopPackage(function)] {
		return Lib
	}
	for _, p := range javaLibPrefixes {
		if strings.HasPrefix(function, p) {
			return Lib
		}
	}
	return Own
}

// IsLibraryPath 源文件路径本身说明是库：模块缓存、vendor、Python 的安装目录、node_modules、Node 的核心模块（node:）、
// -trimpath 编出来带版本的模块路径（github.com/x/y@v1.2.3/z.go）。定位到代码时这些帧不去仓库里对
func IsLibraryPath(file string) bool {
	for _, mark := range libPathMarks {
		if strings.Contains(file, mark) {
			return true
		}
	}
	return strings.HasPrefix(file, "node:") || strings.Contains(file, "@v")
}

// goTopPackage Go 函数全名的导入路径第一段：net/http.(*conn).serve → net；runtime.gopark → runtime；
// github.com/x/y.F → github.com（带点，不会是标准库）
func goTopPackage(function string) string {
	pkg := function
	if i := strings.LastIndex(pkg, "/"); i >= 0 {
		rest := pkg[i+1:]
		if j := strings.Index(rest, "."); j >= 0 {
			pkg = pkg[:i+1+j]
		}
	} else if j := strings.Index(pkg, "."); j >= 0 {
		pkg = pkg[:j]
	}
	if i := strings.Index(pkg, "/"); i >= 0 {
		return pkg[:i]
	}
	return pkg
}

// waitFunctions Go 运行时里让协程停下来等待的函数（协程剖析里栈顶在这些函数上 = 在等）
var waitFunctions = map[string]bool{
	"runtime.gopark": true, "runtime.goparkunlock": true, "runtime.selectgo": true, "runtime.block": true,
	"runtime.chanrecv": true, "runtime.chanrecv1": true, "runtime.chanrecv2": true,
	"runtime.chansend": true, "runtime.chansend1": true,
	"runtime.semacquire1": true, "runtime.notetsleepg": true, "runtime.netpollblock": true, "runtime.timeSleep": true,
	"sync.runtime_Semacquire": true, "sync.runtime_SemacquireMutex": true, "sync.runtime_SemacquireRWMutex": true,
	"sync.runtime_SemacquireRWMutexR": true, "sync.runtime_SemacquireWaitGroup": true, "sync.runtime_notifyListWait": true,
	"internal/poll.runtime_pollWait": true, "time.Sleep": true,
}

// IsWaitFunction 这个函数是不是运行时的等待函数（名单只在这一处）
func IsWaitFunction(function string) bool {
	return waitFunctions[function]
}
