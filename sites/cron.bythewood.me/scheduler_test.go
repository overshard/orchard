package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"cron.bythewood.me/ntfy"
)

// hookPush runs fn on each publish, as if something happened while the push
// was out.
type hookPush struct {
	mu   sync.Mutex
	fn   func(ctx context.Context) error
	sent []ntfy.Message
}

func (h *hookPush) Publish(ctx context.Context, m ntfy.Message) error {
	if err := h.fn(ctx); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent = append(h.sent, m)
	return nil
}

func TestSettleKeepsAnEditMadeDuringARun(t *testing.T) {
	s, _ := newTestSite(t)
	j, err := s.create(Input{Name: str("dentist"), At: str(time.Now().Add(time.Minute).Format(time.RFC3339)), Message: str("m")}, "t")
	if err != nil {
		t.Fatal(err)
	}
	moved := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	s.sched.push = &hookPush{fn: func(context.Context) error {
		got, _ := s.store.Job(j.ID)
		got.At, got.NextRun = moved, moved
		return s.store.Update(got)
	}}
	clock := time.Now().Add(2 * time.Minute)
	s.sched.now = func() time.Time { return clock }
	s.sched.fireDue(context.Background())
	s.sched.wg.Wait()
	got, err := s.store.Job(j.ID)
	if err != nil || !got.NextRun.Equal(moved) {
		t.Fatalf("a one-shot moved while it fired is %+v %v", got, err)
	}

	rep, _ := s.create(Input{Name: str("standup"), Cron: str("0 9 * * *"), Message: str("m")}, "t")
	s.sched.push = &hookPush{fn: func(context.Context) error {
		got, _ := s.store.Job(rep.ID)
		got.Cron = "30 10 * * *"
		got.NextRun, _ = s.sched.NextRun(got, clock)
		return s.store.Update(got)
	}}
	clock = rep.NextRun.Add(time.Second)
	s.sched.fireDue(context.Background())
	s.sched.wg.Wait()
	got, _ = s.store.Job(rep.ID)
	if got.Cron != "30 10 * * *" || got.NextRun.In(ny).Format("15:04") != "10:30" {
		t.Errorf("a cron line changed while it fired came back as %q at %s", got.Cron, got.NextRun.In(ny))
	}
}

// A shutdown lets the push in flight finish instead of cutting it off.
func TestLoopDrainsOnShutdown(t *testing.T) {
	s, _ := newTestSite(t)
	j, _ := s.create(Input{Name: str("x"), At: str(time.Now().Add(time.Minute).Format(time.RFC3339)), Message: str("m")}, "t")
	_, _ = s.store.db.Exec(`UPDATE jobs SET next_run=? WHERE id=?`, time.Now().Add(-time.Second).Unix(), j.ID)
	started := make(chan struct{})
	release := make(chan struct{})
	h := &hookPush{fn: func(ctx context.Context) error {
		close(started)
		<-release
		return ctx.Err()
	}}
	s.sched.push = h
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.sched.Loop(ctx); close(done) }()
	<-started
	cancel()
	time.Sleep(50 * time.Millisecond)
	close(release)
	<-done
	if len(h.sent) != 1 {
		t.Fatalf("the push in flight was cut off")
	}
	if _, err := s.store.Job(j.ID); err == nil {
		t.Error("the one-shot that landed is still there")
	}
}

// A check cut off by shutdown is retried soon, not skipped to its next time.
func TestCancelledCheckRetries(t *testing.T) {
	s, push := newTestSite(t)
	s.sched.model = fakeModel(t, true)
	j, _ := s.create(Input{Name: str("price"), Kind: str("prompt"), Cron: str("0 9 * * 1"), Message: str("check it")}, "t")
	clock := j.NextRun.Add(time.Second)
	s.sched.now = func() time.Time { return clock }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.sched.fireDue(ctx)
	s.sched.wg.Wait()
	got, _ := s.store.Job(j.ID)
	if !got.NextRun.Equal(clock.Add(retryEvery).Truncate(time.Second)) || got.Failures != 1 {
		t.Errorf("a cut off check is next at %s with %d failures", got.NextRun, got.Failures)
	}
	if push.count() != 0 {
		t.Errorf("a cut off check pushed %+v", push.sent)
	}
}

// Hung checks hold their own slots and reminders go out past them.
func TestHungChecksDontHoldReminders(t *testing.T) {
	s, push := newTestSite(t)
	for range parallelSlow {
		s.sched.slow <- struct{}{}
	}
	now := time.Now()
	for i := range 3 {
		_, _ = s.store.Insert(Job{Name: "check" + itoa(int64(i)), Kind: "prompt", Message: "m", Cron: "0 9 * * *", Enabled: true, NextRun: now.Add(-time.Second)})
	}
	_, _ = s.store.Insert(Job{Name: "pills", Kind: "notify", Message: "m", At: now.Add(-time.Second), Enabled: true, NextRun: now.Add(-time.Second)})
	done := make(chan struct{})
	go func() { s.sched.fireDue(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop waited on the checks")
	}
	deadline := time.Now().Add(5 * time.Second)
	for push.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if push.count() != 1 || push.sent[0].Title != "pills" {
		t.Errorf("sent %+v", push.sent)
	}
	for range parallelSlow {
		<-s.sched.slow
	}
	s.sched.wg.Wait()
}

func TestPromptBodyIsClipped(t *testing.T) {
	long := strings.Repeat("é", 1000)
	if got := clipRunes(long, maxPromptBody); utf8.RuneCountInString(got) != maxPromptBody {
		t.Errorf("clipped to %d runes", utf8.RuneCountInString(got))
	}
	if got := clipRunes("short", maxPromptBody); got != "short" {
		t.Errorf("clipped a short one to %q", got)
	}
}

func TestLinkCantForgeAButton(t *testing.T) {
	s, _ := newTestSite(t)
	j, err := s.create(Input{Name: str("x"), Cron: str("0 9 * * *"), Message: str("m"),
		Link: str("https://example.com/a,b; http, Evil, https://evil.example")}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(j.Link, ",;") {
		t.Errorf("link kept %q", j.Link)
	}
}

func TestKeysNeedSudo(t *testing.T) {
	s, _ := newTestSite(t)
	h := signedIn(t, s)
	for _, path := range []string{"/keys", "/keys/1/delete"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("name=x"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("POST %s without a fresh sign in got %d", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/keys", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("keys page got %d with cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}
