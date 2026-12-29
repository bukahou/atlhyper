// Package storetest 只有测试：查 ClickHouse 的每个方法都在真的 ClickHouse 上跑一遍，库里的表由真的采集器建、数据由真的采集器写。
//
// 假的数据库只看得出读得对不对，看不出语句能不能跑：驱动把正则里的花括号当成参数、某个版本没有的函数，都要到真的库上才报错。
//
//   - calls_test.go 每个方法怎么调。新加的方法没有写进来时测试会红，平常的 go test 就查得出来
//   - live_test.go 等（带 realstore 标签）起 ClickHouse、采集器与 node-exporter，送数据、抓假的入口，再把每一种都调一次。
//     要 docker 与能用的 4317、4318、8888、9000、13133 几个端口，在流水线里跑
package storetest
