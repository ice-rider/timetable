package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

// MCPTokenMinTTL and MCPTokenMaxTTL bound the lifetime of issued MCP credentials.
const (
	mcpTokenPrefix = "tt_mcp_"
	mcpTokenBytes  = 32
	mcpPasswordTag = "!mcp-only"
	MCPTokenMinTTL = time.Minute
	MCPTokenMaxTTL = 90 * 24 * time.Hour
)

// MCP authentication and account-management errors distinguish rejected credentials from account state and storage failures.
var (
	ErrMCPInvalidCredential = errors.New("invalid or expired MCP credential")
	ErrMCPAccountNotFound   = errors.New("dedicated MCP account not found")
	ErrMCPAccountDisabled   = errors.New("dedicated MCP account is disabled")
	ErrMCPAccountExists     = errors.New("login already exists")
	ErrMCPAccountInput      = errors.New("invalid MCP account input")
	ErrMCPUnavailable       = errors.New("MCP credential storage unavailable")
)

// MCPAgentGrant contains the public metadata of an issued credential. The
// bearer itself is delivered only through the protected output callback.
type MCPAgentGrant struct {
	Principal Principal
	ExpiresAt time.Time
}

// AuthenticateMCP accepts one raw dedicated bearer value. JWTs, cookies,
// revoked/expired tokens, disabled users and any other role are rejected.
func AuthenticateMCP(ctx context.Context, st *store.Store, bearer string) (Principal, error) {
	hash, valid := mcpCredentialHash(bearer)
	if !valid {
		return Principal{}, ErrMCPInvalidCredential
	}
	if st == nil || st.Pool() == nil {
		return Principal{}, ErrMCPUnavailable
	}
	p := Principal{Role: RoleAIAgent}
	err := st.Pool().QueryRow(ctx, `
		SELECT u.id,u.login FROM mcp_agent_credentials c JOIN users u ON u.id=c.user_id
		WHERE c.token_hash=$1 AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp()
		  AND u.role='ai_agent' AND NOT u.disabled AND u.password_hash=$2`, hash[:], mcpPasswordTag).Scan(&p.UserID, &p.Login)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrMCPInvalidCredential
	}
	if err != nil {
		return Principal{}, ErrMCPUnavailable
	}
	return p, nil
}

func mcpCredentialHash(bearer string) ([sha256.Size]byte, bool) {
	payload, ok := strings.CutPrefix(bearer, mcpTokenPrefix)
	if !ok || len(payload) != base64.RawURLEncoding.EncodedLen(mcpTokenBytes) {
		return [sha256.Size]byte{}, false
	}
	var raw [mcpTokenBytes]byte
	n, err := base64.RawURLEncoding.Strict().Decode(raw[:], []byte(payload))
	if err != nil || n != len(raw) || base64.RawURLEncoding.EncodeToString(raw[:]) != payload {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256([]byte(bearer)), true
}

func newMCPCredential() (string, [sha256.Size]byte, error) {
	var random [mcpTokenBytes]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", [sha256.Size]byte{}, err
	}
	bearer := mcpTokenPrefix + base64.RawURLEncoding.EncodeToString(random[:])
	return bearer, sha256.Sum256([]byte(bearer)), nil
}

func validMCPLogin(login string) bool {
	if len(login) == 0 || len(login) > maxLoginLen {
		return false
	}
	for i, r := range login {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || i != 0 && (r == '-' || r == '_' || r == '.') {
			continue
		}
		return false
	}
	return true
}

func mcpInput(login string, ttl time.Duration, sink func(string) error) error {
	if !validMCPLogin(login) || ttl < MCPTokenMinTTL || ttl > MCPTokenMaxTTL || ttl%time.Second != 0 || sink == nil {
		return ErrMCPAccountInput
	}
	return nil
}

// CreateMCPAgent creates a fresh dedicated AI account and its first credential
// in one transaction. It never converts an existing human or AI login.
func CreateMCPAgent(ctx context.Context, st *store.Store, actor store.Actor, login, name string, ttl time.Duration, sink func(string) error) (MCPAgentGrant, error) {
	return issueMCPAgent(ctx, st, actor, login, name, ttl, sink, true)
}

// RotateMCPAgent atomically replaces a dedicated account's credential. Revoked
// accounts may receive a new credential; disabled accounts may not.
func RotateMCPAgent(ctx context.Context, st *store.Store, actor store.Actor, login string, ttl time.Duration, sink func(string) error) (MCPAgentGrant, error) {
	return issueMCPAgent(ctx, st, actor, login, "", ttl, sink, false)
}

func issueMCPAgent(ctx context.Context, st *store.Store, actor store.Actor, login, name string, ttl time.Duration, sink func(string) error, create bool) (MCPAgentGrant, error) {
	if err := mcpInput(login, ttl, sink); err != nil {
		return MCPAgentGrant{}, err
	}
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
		return MCPAgentGrant{}, ErrMCPAccountInput
	}
	if st == nil || st.Pool() == nil {
		return MCPAgentGrant{}, ErrMCPUnavailable
	}
	bearer, hash, err := newMCPCredential()
	if err != nil {
		return MCPAgentGrant{}, fmt.Errorf("create MCP bearer: %w", err)
	}
	out := MCPAgentGrant{Principal: Principal{Role: RoleAIAgent, Login: login}}
	action := "rotate"
	if create {
		action = "create"
		if name == "" {
			name = login
		}
	}
	_, err = st.WithAudit(ctx, actor, store.Change{Entity: "mcp_agent_credential", Reason: action}, func(_ *db.Queries, tx pgx.Tx, change *store.Change) error {
		if create {
			err := tx.QueryRow(ctx, `INSERT INTO users(login,password_hash,role,display_name)
				VALUES($1,$2,'ai_agent',$3) ON CONFLICT(login) DO NOTHING RETURNING id`, login, mcpPasswordTag, name).Scan(&out.Principal.UserID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMCPAccountExists
			}
			if err != nil {
				return err
			}
		} else {
			id, disabled, eligible, err := lockMCPAgent(ctx, tx, login)
			if err != nil {
				return err
			}
			if !eligible {
				return ErrMCPAccountNotFound
			}
			if disabled {
				return ErrMCPAccountDisabled
			}
			out.Principal.UserID = id
		}
		// Expiry uses the database clock both when issuing and authenticating.
		// UTC is explicit so a TTL in seconds cannot drift across DST.
		err := tx.QueryRow(ctx, `WITH clock AS (SELECT clock_timestamp() AS ts)
			INSERT INTO mcp_agent_credentials(user_id,token_hash,issued_at,expires_at)
			SELECT $1,$2,ts,ts+($3::bigint*interval '1 second') FROM clock
			ON CONFLICT(user_id) DO UPDATE SET token_hash=excluded.token_hash,
				issued_at=excluded.issued_at,expires_at=excluded.expires_at,revoked_at=NULL
			RETURNING expires_at`, out.Principal.UserID, hash[:], int64(ttl/time.Second)).Scan(&out.ExpiresAt)
		if err != nil {
			return err
		}
		if err := sink(bearer); err != nil {
			return err
		}
		change.EntityID = strconv.FormatInt(out.Principal.UserID, 10)
		change.After = map[string]any{"action": action, "expires_at": out.ExpiresAt.UTC()}
		return nil
	})
	if err != nil {
		return MCPAgentGrant{}, err
	}
	return out, nil
}

// RevokeMCPAgent removes the usable hash, retaining the dedicated account and
// role. It can revoke disabled accounts and is safe to repeat.
func RevokeMCPAgent(ctx context.Context, st *store.Store, actor store.Actor, login string) (bool, error) {
	if !validMCPLogin(login) {
		return false, ErrMCPAccountInput
	}
	if st == nil || st.Pool() == nil {
		return false, ErrMCPUnavailable
	}
	changed := false
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "mcp_agent_credential", Reason: "revoke"}, func(_ *db.Queries, tx pgx.Tx, change *store.Change) error {
		id, _, _, err := lockMCPAgent(ctx, tx, login)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE mcp_agent_credentials SET token_hash=NULL,revoked_at=clock_timestamp()
			WHERE user_id=$1 AND revoked_at IS NULL`, id)
		if err != nil {
			return err
		}
		changed = tag.RowsAffected() == 1
		change.EntityID = strconv.FormatInt(id, 10)
		change.After = map[string]any{"action": "revoke", "changed": changed}
		return nil
	})
	return changed && err == nil, err
}

func lockMCPAgent(ctx context.Context, tx pgx.Tx, login string) (int64, bool, bool, error) {
	var id int64
	var disabled, eligible bool
	err := tx.QueryRow(ctx, `SELECT u.id,u.disabled,u.role='ai_agent' AND u.password_hash=$2
		FROM users u JOIN mcp_agent_credentials c ON c.user_id=u.id
		WHERE u.login=$1 FOR UPDATE OF u,c`, login, mcpPasswordTag).Scan(&id, &disabled, &eligible)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, false, ErrMCPAccountNotFound
	}
	return id, disabled, eligible, err
}
