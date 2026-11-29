package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestZhixunUAAAuthorizationUsesDiscoveryAndPKCE(t *testing.T) {
	withOIDCSSRFWhitelist(t, "127.0.0.1")
	var issuer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/.well-known/openid-configuration", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(map[string]string{
			"issuer": issuer, "authorization_endpoint": issuer + "/oauth/authorize",
			"token_endpoint": issuer + "/oauth/token", "userinfo_endpoint": issuer + "/oauth/userinfo",
			"jwks_uri": issuer + "/oauth/jwks.json",
		}))
	}))
	defer server.Close()
	issuer = server.URL
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ISSUER", issuer)
	t.Setenv("ZHIXUN_UAA_CLIENT_ID", "weknora-test")
	t.Setenv("ZHIXUN_UAA_CLIENT_SECRET", "fake-test-secret")
	const redirect = "https://weknora.example/api/v1/auth/oidc/callback"
	t.Setenv("ZHIXUN_UAA_REDIRECT_URI", redirect)
	userService := NewUserService(&config.Config{}, nil, nil, nil, nil, nil)
	response, err := userService.GetOIDCAuthorizationURL(context.Background(), redirect)
	require.NoError(t, err)
	require.NotEmpty(t, response.PKCEVerifier)
	require.Contains(t, response.AuthorizationURL, "code_challenge_method=S256")
	require.Contains(t, response.AuthorizationURL, "scope=openid")
	require.NotEmpty(t, response.Nonce)
	require.True(t, strings.HasPrefix(response.AuthorizationURL, issuer+"/oauth/authorize?"))

	_, err = userService.GetOIDCAuthorizationURL(context.Background(), "https://elsewhere.example/callback")
	require.Error(t, err)
}

func TestZhixunUAADisabledLeavesUpstreamLogin(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "false")
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	userService := NewUserService(&config.Config{}, nil, nil, nil, nil, nil)
	_, err := userService.GetOIDCAuthorizationURL(context.Background(), "https://weknora.example/callback")
	require.EqualError(t, err, "OIDC login is disabled")
	_, err = userService.LoginWithOIDC(context.Background(), "", "", types.TenantProvisioningTenantless, "")
	require.EqualError(t, err, "code is required")
}
