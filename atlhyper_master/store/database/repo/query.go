// 各仓库共用的读写：逐行读、取第一行、数条数、改了几行。关游标与报错的次序只在这里写一遍，
// 仓库只给语句、参数与怎么读一行。on 是库的连接或一个事务
package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

// queryRows 执行查询并逐行扫描；没有行时是空切片，不是 nil（出错时见 collectRows）
func queryRows[T any](ctx context.Context, on database.Queryer, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	rows, err := on.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, []T{}, scan)
}

// queryRowsOrNil 与 queryRows 相同，只是没有行时是 nil：接口送出去是 null 还是 [] 就看这个，两种不能互换
func queryRowsOrNil[T any](ctx context.Context, on database.Queryer, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	rows, err := on.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, nil, scan)
}

// collectRows 把 rows 逐行扫描、接到 into 后面，读完关掉。一行扫描不了就不带结果地返回那个错误；
// 读到一半断开时，已经读到的与错误一起返回。查询本身的错误要另外包一层说明的，自己发查询、用它来读
func collectRows[T any](rows *sql.Rows, into []T, scan func(*sql.Rows) (T, error)) ([]T, error) {
	defer rows.Close()
	for rows.Next() {
		row, err := scan(rows)
		if err != nil {
			return nil, err
		}
		into = append(into, row)
	}
	return into, rows.Err()
}

// queryMap 执行查询，每行读成一个键与一个值；没有行时是空的 map，不是 nil，键相同的后一行算数
func queryMap[K comparable, V any](ctx context.Context, on database.Queryer, scan func(*sql.Rows) (K, V, error), query string, args ...any) (map[K]V, error) {
	rows, err := on.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collectMap(rows, scan)
}

// collectMap 与 collectRows 相同，收成 map
func collectMap[K comparable, V any](rows *sql.Rows, scan func(*sql.Rows) (K, V, error)) (map[K]V, error) {
	defer rows.Close()
	out := map[K]V{}
	for rows.Next() {
		key, value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

// queryRow 取查询结果的第一行；没有行时 found 为假
func queryRow[T any](ctx context.Context, on database.Queryer, scan func(*sql.Rows) (T, error), query string, args ...any) (item T, found bool, err error) {
	rows, err := on.QueryContext(ctx, query, args...)
	if err != nil {
		return item, false, err
	}
	defer rows.Close()

	if !rows.Next() {
		return item, false, rows.Err()
	}
	item, err = scan(rows)
	return item, err == nil, err
}

// queryRowOrNil 取查询结果的第一行；没有行时是 nil, nil，读取出错要报出来
func queryRowOrNil[T any](ctx context.Context, on database.Queryer, scan func(*sql.Rows) (*T, error), query string, args ...any) (*T, error) {
	item, _, err := queryRow(ctx, on, scan, query, args...)
	return item, err
}

// perRow 方言里有的读法收「能 Scan 的」（一行与多行共用），换成逐行扫描要的那种
func perRow[T any](scan func(interface{ Scan(...any) error }) (T, error)) func(*sql.Rows) (T, error) {
	return func(rows *sql.Rows) (T, error) { return scan(rows) }
}

// scanValue 一行只有一列
func scanValue[T any](rows *sql.Rows) (value T, err error) {
	err = rows.Scan(&value)
	return value, err
}

// scanPair 一行两列：键与值
func scanPair[K comparable, V any](rows *sql.Rows) (key K, value V, err error) {
	err = rows.Scan(&key, &value)
	return key, value, err
}

// scanMember 一行只有一列，收成「在不在里面」
func scanMember[K comparable](rows *sql.Rows) (key K, in bool, err error) {
	err = rows.Scan(&key)
	return key, true, err
}

// countRows 执行 COUNT 查询
func countRows[N int | int64](ctx context.Context, on database.Queryer, query string, args ...any) (N, error) {
	var total N
	err := on.QueryRowContext(ctx, query, args...).Scan(&total)
	return total, err
}

// execAffected 执行写语句并返回受影响的行数
func execAffected(ctx context.Context, on database.Queryer, query string, args ...any) (int64, error) {
	result, err := on.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// execChanged 执行写语句，返回有没有改到
func execChanged(ctx context.Context, on database.Queryer, query string, args ...any) (bool, error) {
	n, err := execAffected(ctx, on, query, args...)
	return n > 0, err
}
