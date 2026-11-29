package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	testUAAClientID = "weknora-fake"
	testUAASecret   = "fake+test:credential"
	testUAAPass     = "Fake=user+password"
	testUAARedirect = "https://weknora.example/api/v1/auth/oidc/callback"
	testUAAToken    = "fake-uaa-access-token"
)

func uaaTestService(t *testing.T) (*gorm.DB, interfaces.UserService) {
	t.Helper()
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to run UAA provisioning tests")
	}
	cfg := &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true, Logger: gormlogger.Discard}
	admin, err := gorm.Open(postgres.Open(dsn), cfg)
	require.NoError(t, err)
	adminSQL, err := admin.DB()
	require.NoError(t, err)
	schema := "zx_uaa_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, admin.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() {
		require.NoError(t, admin.Exec("DROP SCHEMA "+schema+" CASCADE").Error)
		require.NoError(t, adminSQL.Close())
	})
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		require.NoError(t, err)
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=" + schema
	}
	db, err := gorm.Open(postgres.Open(dsn), cfg)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{}, &types.User{}, &types.TenantMember{}, &types.AuthToken{}, &types.StorageBackend{},
	))
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX uaa_fixture_member_unique
		ON tenant_members (user_id,tenant_id) WHERE deleted_at IS NULL`).Error)
	migration, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "versioned", "000138_zx_uaa.up.sql"))
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(migration)).Error)
	t.Setenv("STORAGE_TYPE", "local")
	users := apprepo.NewUserRepository(db)
	tokens := apprepo.NewAuthTokenRepository(db)
	tenants := NewTenantService(apprepo.NewTenantRepository(db), apprepo.NewStorageBackendRepository(db), nil)
	members := NewTenantMemberService(apprepo.NewTenantMemberRepository(db), nil, users, tokens)
	return db, NewUserService(&config.Config{}, users, tokens, tenants, members, nil)
}

type fakeUAA struct {
	mu        sync.Mutex
	info      uaaUserInfo
	challenge string
	nonce     string
}

func setupFakeUAA(t *testing.T, method string) *fakeUAA {
	t.Helper()
	withOIDCSSRFWhitelist(t, "127.0.0.1")
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_CLIENT_ID", testUAAClientID)
	t.Setenv("ZHIXUN_UAA_CLIENT_SECRET", testUAASecret)
	t.Setenv("ZHIXUN_UAA_REDIRECT_URI", testUAARedirect)
	t.Setenv("ZHIXUN_UAA_CLIENT_AUTH_METHOD", method)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	fake := &fakeUAA{info: uaaUserInfo{Subject: "uaa-subject-1", PreferredUsername: "same-name", TenantID: "uaa-t1"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		issuer := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		write := func(value any) {
			if err := json.NewEncoder(w).Encode(value); err != nil {
				t.Error("write fake UAA response failed")
			}
		}
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			write(map[string]string{"issuer": issuer, "authorization_endpoint": issuer + "/oauth/authorize",
				"token_endpoint": issuer + "/oauth/token", "userinfo_endpoint": issuer + "/oauth/userinfo",
				"jwks_uri": issuer + "/oauth/jwks.json"})
		case "/oauth/jwks.json":
			write(map[string]any{"keys": []map[string]string{{
				"kty": "RSA", "kid": "fake-key", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}}})
		case "/oauth/userinfo":
			if r.Header.Get("Authorization") != "Bearer "+testUAAToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			write(fake.info)
		case "/oauth/token":
			if err := r.ParseForm(); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if method == "client_secret_post" {
				if r.Header.Get("Authorization") != "" || r.Form.Get("client_id") != testUAAClientID ||
					r.Form.Get("client_secret") != testUAASecret {
					t.Error("wrong client_secret_post authentication")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
			} else {
				id, secret, ok := r.BasicAuth()
				if !ok || id != url.QueryEscape(testUAAClientID) || secret != url.QueryEscape(testUAASecret) ||
					r.Form.Get("client_secret") != "" {
					t.Error("wrong client_secret_basic authentication")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
			}
			token := map[string]string{"access_token": testUAAToken, "token_type": "Bearer"}
			switch r.Form.Get("grant_type") {
			case "password":
				code := "invalid_grant"
				if r.Form.Get("username") == "mfa" && r.Form.Get("password") == testUAAPass {
					code = "mfa_required"
				}
				if r.Form.Get("username") != "valid-username" || r.Form.Get("password") != testUAAPass ||
					r.Form.Get("scope") != "openid" {
					w.WriteHeader(http.StatusBadRequest)
					write(map[string]string{"error": code, "error_description": testUAASecret + " " + testUAAPass})
					return
				}
			case "authorization_code":
				digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if base64.RawURLEncoding.EncodeToString(digest[:]) != fake.challenge || r.Form.Get("redirect_uri") != testUAARedirect {
					w.WriteHeader(http.StatusBadRequest)
					write(map[string]string{"error": "invalid_grant"})
					return
				}
				nonce := fake.nonce
				if r.Form.Get("code") == "wrong-nonce" {
					nonce = "other-flow"
				}
				sub := fake.info.Subject
				if r.Form.Get("code") == "wrong-subject" {
					sub = "different-identity"
				}
				idToken := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
					"iss": issuer, "sub": sub, "aud": testUAAClientID, "nonce": nonce,
					"exp": time.Now().Add(time.Minute).Unix(),
				})
				idToken.Header["kid"] = "fake-key"
				signed, err := idToken.SignedString(key)
				if err != nil {
					t.Error("fake ID token signing failed")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				token["id_token"] = signed
			default:
				t.Error("unexpected grant")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			write(token)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("ZHIXUN_UAA_ISSUER", server.URL)
	return fake
}

func TestZhixunUAAPasswordExchange(t *testing.T) {
	for _, method := range []string{"client_secret_basic", "client_secret_post"} {
		t.Run(method, func(t *testing.T) {
			setupFakeUAA(t, method)
			var logs bytes.Buffer
			logger.SetOutput(&logs)
			t.Cleanup(func() { logger.SetOutput(os.Stdout) })
			ctx := context.Background()
			provider, err := discoverUAA(ctx)
			require.NoError(t, err)
			for _, tac := range []struct {
				login, password string
				want            error
			}{
				{"valid-username", testUAAPass, nil},
				{"valid-username", "wrong-password", errUAADenied},
				{"missing", testUAAPass, errUAADenied},
				{"mfa", "wrong-password", errUAADenied},
				{"mfa", testUAAPass, errUAAMFA},
			} {
				token, err := provider.exchange(ctx, url.Values{
					"grant_type": {"password"}, "scope": {"openid"},
					"username": {tac.login}, "password": {tac.password},
				})
				require.ErrorIs(t, err, tac.want)
				if tac.want == nil {
					info, err := provider.userInfo(ctx, token.AccessToken)
					require.NoError(t, err)
					require.Equal(t, "uaa-subject-1", info.Subject)
				} else {
					require.NotContains(t, err.Error(), testUAASecret)
					require.NotContains(t, err.Error(), testUAAPass)
				}
			}
			require.NotContains(t, logs.String(), testUAASecret)
			require.NotContains(t, logs.String(), testUAAPass)
			require.NotContains(t, logs.String(), testUAAToken)
		})
	}
}

func TestZhixunUAAAccountLifecycle(t *testing.T) {
	fake := setupFakeUAA(t, "")
	db, svc := uaaTestService(t)
	ctx := context.Background()
	users := apprepo.NewUserRepository(db)
	roles := apprepo.NewZhixunUAAStore(db)
	tokens := apprepo.NewAuthTokenRepository(db)
	hash, err := bcrypt.GenerateFromPassword([]byte(testUAAPass), bcrypt.MinCost)
	require.NoError(t, err)
	seed := func(username, email string, admin bool) *types.User {
		u := &types.User{ID: uuid.NewString(), Username: username, Email: email, PasswordHash: string(hash),
			IsActive: true, IsSystemAdmin: admin, CanAccessAllTenants: admin}
		require.NoError(t, users.CreateUser(ctx, u))
		return u
	}
	local := seed("same-name", "local@example.test", false)
	admin := seed("breakglass", "admin@example.test", true)
	for _, login := range []string{local.Email, "missing@example.test"} {
		rejected, err := svc.Login(ctx, &types.LoginRequest{Email: login, Password: testUAAPass})
		require.NoError(t, err)
		require.False(t, rejected.Success)
		require.Equal(t, errUAADenied.Error(), rejected.Message)
	}
	mfa, err := svc.Login(ctx, &types.LoginRequest{Email: "mfa", Password: testUAAPass})
	require.NoError(t, err)
	require.False(t, mfa.Success)
	require.Equal(t, errUAAMFA.Error(), mfa.Message)
	fallback, err := svc.Login(ctx, &types.LoginRequest{Email: admin.Email, Password: testUAAPass})
	require.NoError(t, err)
	require.True(t, fallback.Success)
	require.Equal(t, admin.ID, fallback.User.ID)
	_, err = svc.Register(ctx, &types.RegisterRequest{})
	require.ErrorIs(t, err, errUAAManaged)
	_, _, err = svc.AdminCreateUser(ctx, &types.AdminCreateUserRequest{}, types.TenantProvisioningTenantless)
	require.ErrorIs(t, err, errUAAManaged)

	setClaims := func(info uaaUserInfo) {
		fake.mu.Lock()
		fake.info = info
		fake.mu.Unlock()
	}
	setClaims(uaaUserInfo{Subject: "uaa-subject-1", PreferredUsername: "same-name", TenantID: "uaa-t1",
		PlatformAdmin: true, Roles: []string{"weknora_tenant_admin", "quality", "quality"}})
	password := func() *types.LoginResponse {
		t.Helper()
		response, err := svc.Login(ctx, &types.LoginRequest{Email: "valid-username", Password: testUAAPass})
		require.NoError(t, err)
		require.True(t, response.Success, response.Message)
		return response
	}
	first := password()
	userID, tenantID := first.User.ID, first.ActiveTenant.ID
	require.True(t, first.User.IsSystemAdmin)
	require.True(t, first.User.CanAccessAllTenants)
	require.True(t, *first.User.Preferences.OidcOnlyLogin)
	require.True(t, strings.HasSuffix(first.User.Email, "@uaa.invalid"))
	require.Contains(t, first.User.Username, "same-name-")
	require.Equal(t, types.TenantRoleAdmin, first.Memberships[0].Role)
	require.ErrorIs(t, svc.AdminResetPassword(ctx, userID, "FakePassword9"), errUAAManaged)
	placeholder, err := svc.Login(ctx, &types.LoginRequest{Email: first.User.Email, Password: testUAAPass})
	require.NoError(t, err)
	require.False(t, placeholder.Success)
	require.Equal(t, errUAADenied.Error(), placeholder.Message)
	r, err := roles.ListUserRoleKeys(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, []string{"quality", "weknora_tenant_admin"}, r)

	start, err := svc.GetOIDCAuthorizationURL(ctx, testUAARedirect)
	require.NoError(t, err)
	location, err := url.Parse(start.AuthorizationURL)
	require.NoError(t, err)
	fake.mu.Lock()
	fake.challenge = location.Query().Get("code_challenge")
	fake.nonce = location.Query().Get("nonce")
	fake.mu.Unlock()
	for _, code := range []string{"wrong-nonce", "wrong-subject"} {
		_, err := svc.LoginWithOIDC(ctx, code, testUAARedirect, types.TenantProvisioningTenantless, start.PKCEVerifier)
		require.ErrorIs(t, err, errUAACallback)
	}
	again, err := svc.LoginWithOIDC(ctx, "valid-code", testUAARedirect, types.TenantProvisioningTenantless, start.PKCEVerifier)
	require.NoError(t, err)
	require.False(t, again.IsNewUser)
	require.Equal(t, userID, again.User.ID)
	require.Equal(t, tenantID, again.Tenant.ID)
	require.NotEqual(t, first.RefreshToken, again.RefreshToken)

	setClaims(uaaUserInfo{Subject: "uaa-subject-1", TenantID: "uaa-t1", Roles: []string{"new-role"}})
	demoted := password()
	require.False(t, demoted.User.IsSystemAdmin)
	require.False(t, demoted.User.CanAccessAllTenants)
	require.Equal(t, types.TenantRoleViewer, demoted.Memberships[0].Role)
	saved, err := users.GetUserByID(ctx, admin.ID)
	require.NoError(t, err)
	require.True(t, saved.IsSystemAdmin)
	require.True(t, saved.CanAccessAllTenants)
	replaced, err := roles.ListUserRoleKeys(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, []string{"new-role"}, replaced)
	old, err := tokens.GetTokenByValue(ctx, first.Token)
	require.NoError(t, err)
	require.True(t, old.IsRevoked)
	_, _, err = svc.ValidateToken(ctx, demoted.Token)
	require.NoError(t, err)

	setClaims(uaaUserInfo{Subject: "uaa-subject-1"})
	removed := password()
	require.Nil(t, removed.ActiveTenant)
	require.Zero(t, removed.User.TenantID)
	require.Empty(t, removed.Memberships)
	member, err := apprepo.NewTenantMemberRepository(db).Get(ctx, userID, tenantID)
	require.NoError(t, err)
	require.Equal(t, types.TenantMemberStatusSuspended, member.Status)
	replaced, err = roles.ListUserRoleKeys(ctx, userID)
	require.NoError(t, err)
	require.Empty(t, replaced)

	t.Setenv("ZHIXUN_UAA_PLATFORM_TENANT_NAME", "Test platform")
	setClaims(uaaUserInfo{Subject: "uaa-subject-1", PlatformAdmin: true})
	platform := password()
	require.Equal(t, "Test platform", platform.ActiveTenant.Name)
	require.Equal(t, platform.ActiveTenant.ID, password().ActiveTenant.ID)
	require.Len(t, platform.Memberships, 1)
	require.Equal(t, types.TenantRoleAdmin, platform.Memberships[0].Role)
	setClaims(uaaUserInfo{Subject: "different-subject", TenantID: "uaa-t1", Email: admin.Email})
	collision := password()
	require.NotEqual(t, admin.ID, collision.User.ID)
	require.True(t, strings.HasSuffix(collision.User.Email, "@uaa.invalid"))
}

func TestZhixunUAAConcurrentProvisioning(t *testing.T) {
	setupFakeUAA(t, "")
	db, svc := uaaTestService(t)
	adapter := svc.(*zhixunUAAUserService)
	const attempts = 8
	results := make(chan error, attempts)
	for i := range attempts {
		go func() {
			info := uaaUserInfo{Subject: fmt.Sprintf("subject-%d", i%2), PreferredUsername: "same", TenantID: "shared"}
			_, err := adapter.completeUAALogin(context.Background(), info)
			results <- err
		}()
	}
	for range attempts {
		require.NoError(t, <-results)
	}
	for table, want := range map[string]int64{
		"zx_external_identities": 2, "zx_uaa_tenants": 1, "users": 2, "tenants": 1, "tenant_members": 2,
	} {
		var got int64
		require.NoError(t, db.Table(table).Count(&got).Error)
		require.Equal(t, want, got, table)
	}
}
