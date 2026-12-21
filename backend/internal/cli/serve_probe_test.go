package cli

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

func TestTheProbeLogNumbersEveryRequestOnceWhenWorkersRecordAtOnce(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "probe.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var out bytes.Buffer
	log := &igPrintingLog{IGRequestLog: service.NewIGRequestLog(store.NewRepository(db)), out: &out}

	const n = 60
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			_ = log.Record(context.Background(), instagram.RequestRecord{Endpoint: instagram.EndpointSearch, Status: 200, Outcome: instagram.OutcomeOK, At: time.Now()})
		})
	}
	wg.Wait()

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != n {
		t.Fatalf("printed %d lines, want %d", len(lines), n)
	}
	for i := 1; i <= n; i++ {
		if c := strings.Count(out.String(), fmt.Sprintf("  #%-3d ", i)); c != 1 {
			t.Errorf("request #%d printed %d times, want once", i, c)
		}
	}
}

func TestServeOnABusyPortStopsTheInstagramRunnerAndReturnsTheError(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	_, port, _ := net.SplitHostPort(busy.Addr().String())
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "serve.db"))
	t.Setenv("ENABLED_PLATFORMS", "instagram")
	t.Setenv("IG_SESSION_COOKIE", "csrftoken=csrf-SECRET-1; sessionid=1%3Asession-SECRET; ds_user_id=17841400000000001")

	done := make(chan error, 1)
	go func() {
		var stdout, stderr bytes.Buffer
		done <- Run([]string{"serve", "--host", "127.0.0.1", "--port", port}, &stdout, &stderr)
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Error("serve on a busy port returned no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not return after the port was busy: the Instagram runner was not stopped")
	}
}
