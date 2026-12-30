package clickhouse

import (
	"context"
	"errors"
	"testing"
	"time"
)

// 独占：等在跑的结束，做的时候没有别的在跑，新来的等着、之后照常
func TestAlone_NoQueryRunsMeanwhile(t *testing.T) {
	srv := &slowCH{cost: 50 * time.Millisecond}
	c := newTestClient(srv)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for range 8 {
		go func() {
			for ctx.Err() == nil {
				if rows, err := c.Query(ctx, "SELECT 1"); err == nil {
					_ = rows.Close()
				}
			}
		}()
	}
	time.Sleep(20 * time.Millisecond)
	for range 5 {
		before := srv.total.Load()
		err := c.Alone(ctx, time.Second, func() error {
			for range 10 {
				if n := srv.running.Load(); n != 0 {
					t.Fatalf("独占的时候还有 %d 条在跑", n)
				}
				time.Sleep(2 * time.Millisecond)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		if srv.total.Load() <= before {
			t.Error("独占之后查询没有接着跑")
		}
	}
}

// 等不到空当：不做，也不再挡着后面的
func TestAlone_GivesUp(t *testing.T) {
	c := newTestClient(&slowCH{cost: 300 * time.Millisecond})
	started := make(chan struct{})
	go func() {
		close(started)
		if rows, err := c.Query(context.Background(), "SELECT 1"); err == nil {
			_ = rows.Close()
		}
	}()
	<-started
	time.Sleep(20 * time.Millisecond)
	did := false
	if err := c.Alone(context.Background(), 30*time.Millisecond, func() error { did = true; return nil }); !errors.Is(err, errBusy) || did {
		t.Errorf("err = %v，做了 = %v", err, did)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, err := c.Query(ctx, "SELECT 1")
	if err != nil {
		t.Fatalf("放弃之后查不了：%v", err)
	}
	_ = rows.Close()
}
