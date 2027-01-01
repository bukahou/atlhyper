package codeframe

import "testing"

func TestClassOf(t *testing.T) {
	cases := []struct {
		name, function, file string
		want                 Class
	}{
		{"Go 标准库（安装目录）", "net/http.(*conn).serve", "/usr/local/go/src/net/http/server.go", Lib},
		{"Go 运行时", "runtime.goexit", "/usr/local/go/src/runtime/asm_amd64.s", Lib},
		{"Go 标准库（-trimpath）", "database/sql.(*DB).conn", "database/sql/sql.go", Lib},
		{"Go 模块缓存", "github.com/jackc/pgx/v5.(*Conn).Query", "/root/go/pkg/mod/github.com/jackc/pgx/v5@v5.7.1/conn.go", Lib},
		{"Go 模块（-trimpath，带版本）", "go.opentelemetry.io/otel/sdk/trace.(*span).End", "go.opentelemetry.io/otel/sdk@v1.47.0/trace/span.go", Lib},
		{"Go vendor", "github.com/x/y.F", "/build/vendor/github.com/x/y/f.go", Lib},
		{"自己的代码（模块名不带点）", "AtlHyper/atlhyper_master_v2/errorgroups.(*Service).List", "/build/atlhyper_master_v2/errorgroups/service.go", Own},
		{"自己的代码（路径里有 /src/）", "example.com/shop/inventory.(*Client).ReserveStock", "/home/dev/src/shop/inventory/client.go", Own},
		{"自己的代码（-trimpath）", "example.com/shop/order.(*Service).CreateOrder", "example.com/shop/order/service.go", Own},
		{"JVM 运行时", "java.util.concurrent.ThreadPoolExecutor.runWorker", "ThreadPoolExecutor.java", Lib},
		{"JVM 自己的代码", "com.example.shop.CheckoutController.post", "CheckoutController.java", Own},
		{"Python 安装目录", "requests.adapters.send", "/usr/lib/python3/site-packages/requests/adapters.py", Lib},
		{"Python 自己的代码", "app.handlers.checkout", "/app/handlers.py", Own},
		{"Node 依赖", "Layer.handle", "/app/node_modules/express/lib/router/layer.js", Lib},
		{"Node 内部", "processTicksAndRejections", "node:internal/process/task_queues", Lib},
		{"Node 核心模块", "EventEmitter.emit", "node:events", Lib},
		{"JVM 框架：Spring", "org.springframework.web.servlet.DispatcherServlet.doDispatch", "DispatcherServlet.java", Lib},
		{"JVM 框架：Netty", "io.netty.channel.nio.NioEventLoop.run", "NioEventLoop.java", Lib},
		{"JVM 常用库：Jackson", "com.fasterxml.jackson.databind.ObjectMapper.readValue", "ObjectMapper.java", Lib},
		{"Python 标准库", "socket.create_connection", "/usr/local/lib/python3.12/socket.py", Lib},
		{"Python 自己的代码", "app.views.checkout", "/app/app/views.py", Own},
	}
	for _, c := range cases {
		if got := ClassOf(c.function, c.file); got != c.want {
			t.Errorf("%s：%s，期望 %s", c.name, got, c.want)
		}
	}
}

func TestIsWaitFunction(t *testing.T) {
	for _, f := range []string{"runtime.gopark", "runtime.selectgo", "sync.runtime_SemacquireMutex", "internal/poll.runtime_pollWait"} {
		if !IsWaitFunction(f) {
			t.Errorf("%s 是等待函数", f)
		}
	}
	for _, f := range []string{"runtime.mallocgc", "main.main", ""} {
		if IsWaitFunction(f) {
			t.Errorf("%s 不是等待函数", f)
		}
	}
}
