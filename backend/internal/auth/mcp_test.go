package auth

import (
	"bytes"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func TestMCPBearerCanonicalForm(t *testing.T) {
	bearer, hash, err := newMCPCredential()
	if err != nil {
		t.Fatal(err)
	}
	for _, rejected := range []string{"", "Bearer " + bearer, bearer + "=", bearer + "\n", bearer[:len(bearer)-1]} {
		if _, ok := mcpCredentialHash(rejected); ok {
			t.Fatal("accepted a noncanonical MCP bearer")
		}
	}
	got, ok := mcpCredentialHash(bearer)
	if !ok || got != hash {
		t.Fatal("canonical bearer did not reproduce the stored hash")
	}
}

func TestMCPAgentCredentialLifecycle(t *testing.T) {
	svc, st, web := newTestService(t)
	ctx := t.Context()
	operator := store.Actor{Type: db.ActorTypeHuman, ID: "operator:test"}
	const login = "agent-test"
	var bearer string
	sink := func(secret string) error { bearer = secret; return nil }
	issued, err := CreateMCPAgent(ctx, st, operator, login, "Test agent", time.Hour, sink)
	if err != nil {
		t.Fatal(err)
	}
	original := bearer
	assertRejected := func(token string) {
		t.Helper()
		if _, err := AuthenticateMCP(ctx, st, token); !errors.Is(err, ErrMCPInvalidCredential) {
			t.Fatalf("expected generic invalid credential, got %v", err)
		}
	}
	p, err := AuthenticateMCP(ctx, st, bearer)
	if err != nil || p != issued.Principal || p.Role != RoleAIAgent || p.SessionID != 0 {
		t.Fatalf("dedicated principal not restored: %+v / %v", p, err)
	}
	var hash []byte
	if err := st.Pool().QueryRow(ctx, "SELECT token_hash FROM mcp_agent_credentials WHERE user_id=$1", p.UserID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	expected, _ := mcpCredentialHash(bearer)
	if !bytes.Equal(hash, expected[:]) || bytes.Equal(hash, []byte(bearer)) {
		t.Fatal("stored credential is not solely the expected hash")
	}
	if response := do(t, web, call{method: http.MethodPost, path: "/api/auth/login", body: loginBody(login, original)}); response.Code != http.StatusUnauthorized {
		t.Fatalf("dedicated account started a web session: %d", response.Code)
	}
	legacyJWT, _, err := svc.tokens.Issue(p)
	if err != nil {
		t.Fatal(err)
	}
	assertRejected(legacyJWT)
	if response := do(t, web, call{method: http.MethodGet, path: "/api/auth/me", bearer: legacyJWT}); response.Code != http.StatusUnauthorized {
		t.Fatalf("existing AI JWT should not cross the web boundary: %d", response.Code)
	}
	if _, err := CreateMCPAgent(ctx, st, operator, "admin", "", time.Hour, sink); !errors.Is(err, ErrMCPAccountExists) {
		t.Fatalf("create could convert an existing login: %v", err)
	}
	if _, err := RotateMCPAgent(ctx, st, operator, "admin", time.Hour, sink); !errors.Is(err, ErrMCPAccountNotFound) {
		t.Fatalf("rotate could convert an existing login: %v", err)
	}
	failure := errors.New("temporary secret file write failure")
	if _, err := RotateMCPAgent(ctx, st, operator, login, time.Hour, func(string) error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("rotate did not roll back failed output: %v", err)
	}
	if _, err := AuthenticateMCP(ctx, st, original); err != nil {
		t.Fatal("failed rotation invalidated the original token")
	}
	if _, err := RotateMCPAgent(ctx, st, operator, login, time.Hour, sink); err != nil {
		t.Fatal(err)
	}
	assertRejected(original)
	if _, err := st.Pool().Exec(ctx, `UPDATE mcp_agent_credentials SET issued_at=clock_timestamp()-interval '2 hours',
		expires_at=clock_timestamp()-interval '1 hour' WHERE user_id=$1`, p.UserID); err != nil {
		t.Fatal(err)
	}
	assertRejected(bearer)
	if _, err := RotateMCPAgent(ctx, st, operator, login, time.Hour, sink); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool().Exec(ctx, `UPDATE users SET disabled=true WHERE id=$1`, p.UserID); err != nil {
		t.Fatal(err)
	}
	assertRejected(bearer)
	if _, err := RotateMCPAgent(ctx, st, operator, login, time.Hour, sink); !errors.Is(err, ErrMCPAccountDisabled) {
		t.Fatalf("rotate enabled a disabled user: %v", err)
	}
	if changed, err := RevokeMCPAgent(ctx, st, operator, login); !changed || err != nil {
		t.Fatalf("revoke disabled account: %t / %v", changed, err)
	}
	if changed, err := RevokeMCPAgent(ctx, st, operator, login); changed || err != nil {
		t.Fatalf("repeat revoke: %t / %v", changed, err)
	}
	if _, err := st.Pool().Exec(ctx, `UPDATE users SET disabled=false WHERE id=$1`, p.UserID); err != nil {
		t.Fatal(err)
	}
	assertRejected(bearer)
}
