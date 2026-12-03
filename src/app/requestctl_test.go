package app

import (
	"testing"
	"time"
)

func TestStreamCRequestStopFlow(t *testing.T) {
	now := time.Now()
	c := scReqBegin("req-1", now)
	if c.Status != "running" {
		t.Fatalf("status = %q", c.Status)
	}
	stopped, after := scReqStop("req-1")
	if !stopped || after.Status != "stopping" {
		t.Fatalf("stop = %v %+v", stopped, after)
	}
	if stopped, _ := scReqStop("req-1"); stopped {
		t.Fatal("a second stop request should say nothing is running")
	}
	scReqSet("req-1", "stopped", "اتوقف")
	if stopped, _ := scReqStop("req-1"); stopped {
		t.Fatal("a stopped request cannot be stopped again")
	}
	if stopped, _ := scReqStop("nope"); stopped {
		t.Fatal("unknown request should not report a stop")
	}
}

func TestStreamCRetryDecision(t *testing.T) {
	if wait, ok := scRetryDecision(429, 1); !ok || wait != time.Second {
		t.Fatalf("429 attempt 1: %v %v", wait, ok)
	}
	if wait, ok := scRetryDecision(500, 3); !ok || wait != 4*time.Second {
		t.Fatalf("500 attempt 3: %v %v", wait, ok)
	}
	if _, ok := scRetryDecision(400, 1); ok {
		t.Fatal("400 must not be retried")
	}
	if _, ok := scRetryDecision(401, 1); ok {
		t.Fatal("401 must not be retried")
	}
	if _, ok := scRetryDecision(503, 6); ok {
		t.Fatal("no retry after 5 attempts")
	}
	if wait, ok := scRetryDecision(503, 5); !ok || wait > 30*time.Second {
		t.Fatalf("backoff must stay under the cap: %v %v", wait, ok)
	}
	if _, ok := scRetryDecision(503, 10); ok {
		t.Fatal("no retry far past the attempt limit")
	}
}

func TestStreamCRequestAttempts(t *testing.T) {
	scReqBegin("req-2", time.Now())
	if n := scReqAttempt("req-2"); n != 1 {
		t.Fatalf("attempt = %d", n)
	}
	if n := scReqAttempt("req-2"); n != 2 {
		t.Fatalf("attempt = %d", n)
	}
	if c, ok := scReqGet("req-2"); !ok || c.Attempts != 2 {
		t.Fatalf("state = %+v %v", c, ok)
	}
}
