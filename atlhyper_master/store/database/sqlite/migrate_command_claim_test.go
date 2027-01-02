package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/command"
)

// 第 88 版：交给 Agent 之前先记执行中，等待中从此只表示没被取走。第 87 版留在等待中的分不清交没交出去，按已取走算；
// 别的状态不动。两种库上占用与撤回都只有一个成
func TestMigrate_CommandClaim(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 87)
	commands := NewDialect().Command()
	insert := func(conn *sql.DB, id, status string) {
		t.Helper()
		// 第 87 版就有的那几列：现在的写法会写后来才加的列
		if _, err := conn.Exec(`INSERT INTO command_history (command_id, cluster_id, action, status, created_at) VALUES (?, 'c1', ?, ?, ?)`,
			id, command.ActionRestart, status, database.Stamp(time.Now())); err != nil {
			t.Fatal(err)
		}
	}
	statusOf := func(conn *sql.DB, id string) (status string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT status FROM command_history WHERE command_id = ?`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		return status
	}
	insert(existing, "old-pending", command.StatusPending)
	insert(existing, "old-success", command.StatusSuccess)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 87 版升级: %v", err)
	}
	if got := statusOf(existing, "old-pending"); got != command.StatusRunning {
		t.Errorf("升级前留在等待中的按已取走算：%s", got)
	}
	if got := statusOf(existing, "old-success"); got != command.StatusSuccess {
		t.Errorf("已有结论的不动：%s", got)
	}
	affected := func(conn *sql.DB, q string, args []any) int64 {
		t.Helper()
		res, err := conn.Exec(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := res.RowsAffected()
		return n
	}
	for label, conn := range map[string]*sql.DB{"第 87 版的已有库": existing, "空库": openLatestTestDB(t)} {
		insert(conn, "taken-first", command.StatusPending)
		insert(conn, "revoked-first", command.StatusPending)
		claim, claimArgs := commands.Claim("taken-first", time.Now())
		revoke, revokeArgs := commands.Revoke("taken-first", "撤回", time.Now())
		if a, b := affected(conn, claim, claimArgs), affected(conn, revoke, revokeArgs); a != 1 || b != 0 || statusOf(conn, "taken-first") != command.StatusRunning {
			t.Errorf("%s：先取走的撤不掉：%d %d %s", label, a, b, statusOf(conn, "taken-first"))
		}
		claim, claimArgs = commands.Claim("revoked-first", time.Now())
		revoke, revokeArgs = commands.Revoke("revoked-first", "撤回", time.Now())
		if a, b := affected(conn, revoke, revokeArgs), affected(conn, claim, claimArgs); a != 1 || b != 0 || statusOf(conn, "revoked-first") != command.StatusRevoked {
			t.Errorf("%s：先撤回的取不走：%d %d %s", label, a, b, statusOf(conn, "revoked-first"))
		}
	}
}
