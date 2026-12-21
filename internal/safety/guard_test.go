package safety

import (
	"net/http/httptest"
	"testing"
)

func TestGuardPolicies(t *testing.T) {
	g := &Guard{ReadOnly: true, DenyApps: DefaultDenyApps, Token: "super-secret-token-123"}
	if err := g.CheckWrite("click"); err == nil {
		t.Fatal("expected read-only guard to block click")
	}
	if err := g.CheckSensitiveTarget("KeePass.exe", "MyVault"); err == nil {
		t.Fatal("expected KeePass to be blocked")
	}
	if err := g.CheckSensitiveTarget("notepad.exe", "notes.txt"); err != nil {
		t.Fatalf("unexpected block for notepad: %v", err)
	}
	if err := g.ValidateHTTPBind("127.0.0.1:8788"); err != nil {
		t.Fatalf("loopback should pass: %v", err)
	}
	weak := &Guard{Token: "short"}
	if err := weak.ValidateHTTPBind("0.0.0.0:8788"); err == nil {
		t.Fatal("expected non-loopback weak token to be refused")
	}
	if err := g.ValidateHTTPBind("0.0.0.0:8788"); err != nil {
		t.Fatalf("expected non-loopback strong token to pass: %v", err)
	}

	req := httptest.NewRequest("POST", "http://127.0.0.1:8788/mcp", nil)
	if err := g.AuthorizeHTTP(req); err == nil {
		t.Fatal("expected missing bearer token rejection")
	}
	req.Header.Set("Authorization", "Bearer super-secret-token-123")
	if err := g.AuthorizeHTTP(req); err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	req.Header.Set("Origin", "https://evil.example")
	if err := g.AuthorizeHTTP(req); err == nil {
		t.Fatal("expected disallowed Origin rejection")
	}
	req.Header.Set("Origin", "http://localhost:3000")
	if err := g.AuthorizeHTTP(req); err != nil {
		t.Fatalf("localhost Origin rejected: %v", err)
	}
}
