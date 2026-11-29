package auth

import (
	"testing"
	"time"
)

func TestTokenSignVerify(t *testing.T) {
	s := NewSigner("secret-1")
	tok := s.Issue(Claims{UID: 7, User: "ops", Role: "operator", Exp: time.Now().Add(time.Minute).Unix()})
	c, err := s.Verify(tok)
	if err != nil || c.UID != 7 || c.Role != "operator" {
		t.Fatalf("verify: %v %+v", err, c)
	}
	if _, err := NewSigner("secret-2").Verify(tok); err == nil {
		t.Fatal("token verified with wrong secret")
	}
	if _, err := s.Verify(tok[:len(tok)-2] + "xx"); err == nil {
		t.Fatal("tampered token verified")
	}
	expired := s.Issue(Claims{UID: 1, Exp: time.Now().Add(-time.Second).Unix()})
	if _, err := s.Verify(expired); err == nil {
		t.Fatal("expired token verified")
	}
}

func TestTicketSingleUse(t *testing.T) {
	ts := NewTicketStore()
	id := ts.Issue(&Ticket{Kind: "ssh", ServerID: 3}, time.Minute)
	if _, err := ts.Take(id, "rdp"); err == nil {
		t.Fatal("wrong kind accepted")
	}
	id = ts.Issue(&Ticket{Kind: "ssh", ServerID: 3}, time.Minute)
	if tk, err := ts.Take(id, "ssh"); err != nil || tk.ServerID != 3 {
		t.Fatal(err)
	}
	if _, err := ts.Take(id, "ssh"); err == nil {
		t.Fatal("ticket reused")
	}
	id = ts.Issue(&Ticket{Kind: "ssh"}, -time.Second)
	if _, err := ts.Take(id, "ssh"); err == nil {
		t.Fatal("expired ticket accepted")
	}
}

func TestPassword(t *testing.T) {
	h, _ := HashPassword("Admin@12345")
	if !CheckPassword(h, "Admin@12345") || CheckPassword(h, "admin@12345") {
		t.Fatal("password check wrong")
	}
}
