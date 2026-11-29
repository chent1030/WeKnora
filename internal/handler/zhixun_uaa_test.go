package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type zhixunLoginStub struct {
	interfaces.UserService
	login string
}

func (s *zhixunLoginStub) Login(_ context.Context, req *types.LoginRequest) (*types.LoginResponse, error) {
	s.login = req.Email
	return &types.LoginResponse{Message: "Invalid email or password"}, nil
}

func TestZhixunUAAAuthHTTPConfiguration(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_LOGIN_TEXT", "公司统一认证")
	t.Setenv("ZHIXUN_UAA_PROJECT_NAME", "Test project")
	t.Setenv("ZHIXUN_UAA_CLIENT_SECRET", "fake-http-test-secret")
	svc := &zhixunLoginStub{}
	h := NewAuthHandler(&config.Config{Auth: &config.AuthConfig{
		RegistrationMode: config.AuthRegistrationModeSelfServe,
	}}, svc, nil, nil, nil)
	r := gin.New()
	r.GET("/auth/config", h.GetAuthConfig)
	r.GET("/auth/oidc/config", h.ZhixunOIDCConfig)
	r.POST("/auth/login", h.Login)
	for _, test := range []struct{ route, want string }{
		{"/auth/config", `"registration_mode":"invite_only"`},
		{"/auth/oidc/config", `"login_text":"公司统一认证"`},
	} {
		res := httptest.NewRecorder()
		r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, test.route, nil))
		require.Equal(t, http.StatusOK, res.Code)
		require.Contains(t, res.Body.String(), test.want)
		require.NotContains(t, res.Body.String(), "fake-http-test-secret")
	}
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(
		`{"email":"login-name","password":"fakepass"}`,
	))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(res, req)
	require.Equal(t, http.StatusUnauthorized, res.Code)
	require.Equal(t, "login-name", svc.login)
	t.Setenv("ZHIXUN_POLICY_ENABLED", "false")
	res = httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/auth/config", nil))
	require.Contains(t, res.Body.String(), `"registration_mode":"self_serve"`)
	res = httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/auth/oidc/config", nil))
	require.Contains(t, res.Body.String(), `"enabled":false`)
	require.NotContains(t, res.Body.String(), "login_text")
}
