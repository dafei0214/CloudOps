package auth

import (
	"testing"
	"time"
)

func TestFailLimiter(t *testing.T) {
	l := NewFailLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if l.Blocked("1.2.3.4") {
			t.Fatalf("blocked too early at %d", i)
		}
		l.Fail("1.2.3.4")
	}
	if !l.Blocked("1.2.3.4") {
		t.Fatal("not blocked after limit")
	}
	if l.Blocked("5.6.7.8") {
		t.Fatal("other IP blocked")
	}
	l.Reset("1.2.3.4")
	if l.Blocked("1.2.3.4") {
		t.Fatal("reset did not clear")
	}
}
