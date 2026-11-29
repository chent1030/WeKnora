package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

func TestZhixunLoginWithOIDCProvisioning(t *testing.T) {
	withOIDCSSRFWhitelist(t, "127.0.0.1")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"access_token\":\"fixture\"}"))
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"sub\":\"fixture\",\"email\":\"oidc@example.test\",\"name\":\"oidc-fixture\"}"))
	})
	provider := httptest.NewServer(mux)
	t.Cleanup(provider.Close)

	for _, tc := range []struct {
		name      string
		enabled   string
		existing  bool
		wantNew   bool
		wantError string
	}{
		{name: "first login blocked", enabled: "true", wantError: "账号由统一认证中心管理"},
		{name: "existing account still signs in", enabled: "true", existing: true},
		{name: "disabled policy permits provisioning", enabled: "false", wantNew: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZHIXUN_POLICY_ENABLED", tc.enabled)
			users := &zhixunOIDCUsers{}
			if tc.existing {
				users.user = &types.User{ID: "existing", Email: "oidc@example.test", IsActive: true}
			}
			svc := &userService{
				config: &config.Config{OIDCAuth: &config.OIDCAuthConfig{
					Enable:                true,
					AuthorizationEndpoint: provider.URL + "/authorize",
					TokenEndpoint:         provider.URL + "/token",
					UserInfoEndpoint:      provider.URL + "/userinfo",
				}},
				userRepo:  users,
				tokenRepo: zhixunOIDCTokens{},
			}
			resp, err := svc.LoginWithOIDC(
				context.Background(), "fixture", "https://app.example.test/callback",
				types.TenantProvisioningTenantless, "",
			)
			if tc.wantError != "" {
				require.EqualError(t, err, tc.wantError)
				require.Nil(t, resp)
				require.Nil(t, users.user)
				return
			}
			require.NoError(t, err)
			require.True(t, resp.Success)
			require.Equal(t, tc.wantNew, resp.IsNewUser)
			require.Equal(t, users.user.ID, resp.User.ID)
		})
	}
}

type zhixunOIDCUsers struct {
	interfaces.UserRepository
	user *types.User
}

func (r *zhixunOIDCUsers) GetUserByEmail(_ context.Context, _ string) (*types.User, error) {
	return r.user, nil
}

func (r *zhixunOIDCUsers) GetUserByUsername(_ context.Context, _ string) (*types.User, error) {
	return nil, nil
}

func (r *zhixunOIDCUsers) CreateUser(_ context.Context, user *types.User) error {
	r.user = user
	return nil
}

func (r *zhixunOIDCUsers) UpdateUser(_ context.Context, user *types.User) error {
	r.user = user
	return nil
}

type zhixunOIDCTokens struct {
	interfaces.AuthTokenRepository
}

func (zhixunOIDCTokens) CreateToken(context.Context, *types.AuthToken) error {
	return nil
}
