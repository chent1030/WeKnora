package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var (
	errUAAConfig   = errors.New("统一认证服务配置不可用")
	errUAAProvider = errors.New("统一认证服务暂不可用")
	errUAACallback = errors.New("统一认证登录失败")
	errUAAMFA      = errors.New("该账号已启用多因素认证,请使用统一认证登录")
	errUAADenied   = errors.New("Invalid email or password")
	errUAAManaged  = errors.New(zhixun.AccountManagedMessage)
)

const uaaPasswordPrefix = "!uaa:"

type zhixunUAAUserService struct {
	*userService
	store *apprepo.ZhixunUAAStore
}

func zhixunUserService(upstream *userService) interfaces.UserService {
	if !zhixun.UAAEnabled() {
		return upstream
	}
	source, _ := upstream.userRepo.(interface {
		ZhixunUAAStore() *apprepo.ZhixunUAAStore
	})
	service := &zhixunUAAUserService{userService: upstream}
	if source != nil {
		service.store = source.ZhixunUAAStore()
	}
	return service
}

type uaaProvider struct {
	client      *http.Client
	oidc        *config.OIDCAuthConfig
	redirectURI string
	userInfoURL string
	authMethod  string
}

type uaaUserInfo struct {
	Subject           string   `json:"sub"`
	PreferredUsername string   `json:"preferred_username"`
	Name              string   `json:"name"`
	Email             string   `json:"email"`
	TenantID          string   `json:"tenant_id"`
	PlatformAdmin     bool     `json:"platform_admin"`
	Roles             []string `json:"roles"`
}

func discoverUAA(ctx context.Context) (*uaaProvider, error) {
	issuer := strings.TrimRight(zhixun.UAAEnv("ISSUER"), "/")
	origin, err := url.Parse(issuer)
	if err != nil || !uaaWebURL(origin) || origin.RawQuery != "" || origin.ForceQuery {
		return nil, errUAAConfig
	}
	redirect := zhixun.UAAEnv("REDIRECT_URI")
	callback, err := url.Parse(redirect)
	clientID, secret := zhixun.UAAEnv("CLIENT_ID"), os.Getenv("ZHIXUN_UAA_CLIENT_SECRET")
	if err != nil || !uaaWebURL(callback) || clientID == "" || secret == "" {
		return nil, errUAAConfig
	}
	authMethod := zhixun.UAAEnv("CLIENT_AUTH_METHOD")
	if authMethod == "" {
		authMethod = "client_secret_basic"
	}
	if authMethod != "client_secret_basic" && authMethod != "client_secret_post" {
		return nil, errUAAConfig
	}
	client := newOIDCHTTPClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	discoveryURL := issuer + "/.well-known/openid-configuration"
	if validateOIDCEndpoint("UAA discovery", discoveryURL, true) != nil {
		return nil, errUAAConfig
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return nil, errUAAConfig
	}
	var doc oidcDiscoveryDocument
	if err := doUAAJSON(client, req, &doc); err != nil {
		return nil, err
	}
	if doc.Issuer != issuer {
		return nil, errUAAConfig
	}
	for _, endpoint := range []string{doc.AuthorizationEndpoint, doc.TokenEndpoint, doc.UserInfoEndpoint, doc.JwksURI} {
		u, err := url.Parse(endpoint)
		if err != nil || !uaaWebURL(u) || u.Scheme != origin.Scheme || u.Host != origin.Host ||
			validateOIDCEndpoint("UAA", endpoint, true) != nil {
			return nil, errUAAConfig
		}
	}
	return &uaaProvider{
		client: client, redirectURI: redirect, authMethod: authMethod, userInfoURL: doc.UserInfoEndpoint,
		oidc: &config.OIDCAuthConfig{
			Enable: true, PKCEEnabled: true, Scopes: []string{"openid"},
			IssuerURL: issuer, ClientID: clientID, ClientSecret: secret,
			AuthorizationEndpoint: doc.AuthorizationEndpoint, TokenEndpoint: doc.TokenEndpoint,
			UserInfoEndpoint: doc.UserInfoEndpoint, JwksURI: doc.JwksURI,
			ProviderDisplayName: zhixun.UAAEnv("PROJECT_NAME"),
		},
	}, nil
}

func uaaWebURL(u *url.URL) bool {
	if u == nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	hostname := u.Hostname()
	ip := net.ParseIP(hostname)
	return u.Scheme == "https" || (u.Scheme == "http" &&
		(hostname == "localhost" || (ip != nil && ip.IsLoopback())))
}

func doUAAJSON(client *http.Client, req *http.Request, value any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return errUAAProvider
	}
	defer resp.Body.Close()
	body := io.LimitReader(resp.Body, 1<<20)
	if resp.StatusCode != http.StatusOK {
		if req.Method == http.MethodPost && resp.StatusCode == http.StatusBadRequest {
			var failure struct {
				Code string `json:"error"`
			}
			if json.NewDecoder(body).Decode(&failure) == nil {
				switch failure.Code {
				case "mfa_required":
					return errUAAMFA
				case "invalid_grant":
					return errUAADenied
				}
			}
		}
		return errUAAProvider
	}
	if err := json.NewDecoder(body).Decode(value); err != nil {
		return errUAAProvider
	}
	return nil
}

func (p *uaaProvider) exchange(ctx context.Context, form url.Values) (oidcTokenResponse, error) {
	if p.authMethod == "client_secret_post" {
		form.Set("client_id", p.oidc.ClientID)
		form.Set("client_secret", p.oidc.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.oidc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return oidcTokenResponse{}, errUAAProvider
	}
	if p.authMethod == "client_secret_basic" {
		// UAA decodes OAuth Basic values using form encoding.
		req.SetBasicAuth(url.QueryEscape(p.oidc.ClientID), url.QueryEscape(p.oidc.ClientSecret))
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token oidcTokenResponse
	if err := doUAAJSON(p.client, req, &token); err != nil {
		return token, err
	}
	if token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") {
		return oidcTokenResponse{}, errUAAProvider
	}
	return token, nil
}

func (p *uaaProvider) userInfo(ctx context.Context, accessToken string) (uaaUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.userInfoURL, nil)
	if err != nil {
		return uaaUserInfo{}, errUAAProvider
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	var info uaaUserInfo
	if err := doUAAJSON(p.client, req, &info); err != nil {
		return info, err
	}
	if strings.TrimSpace(info.Subject) == "" {
		return uaaUserInfo{}, errUAAProvider
	}
	return info, nil
}

func (s *zhixunUAAUserService) GetOIDCAuthorizationURL(ctx context.Context, redirectURI string) (*types.OIDCAuthURLResponse, error) {
	provider, err := discoverUAA(ctx)
	if err != nil {
		return nil, err
	}
	if redirectURI != provider.redirectURI {
		return nil, errUAAConfig
	}
	builder := &userService{config: &config.Config{OIDCAuth: provider.oidc}}
	response, err := builder.GetOIDCAuthorizationURL(ctx, provider.redirectURI)
	if err != nil {
		return nil, errUAAConfig
	}
	// The upstream verifier cookie also binds the provider's ID token to this
	// flow. The domain-separated hash reveals neither the verifier nor state.
	authURL, err := url.Parse(response.AuthorizationURL)
	if err != nil {
		return nil, errUAAConfig
	}
	query := authURL.Query()
	query.Set("nonce", uaaOIDCNonce(response.PKCEVerifier))
	authURL.RawQuery = query.Encode()
	response.AuthorizationURL = authURL.String()
	return response, nil
}

func uaaOIDCNonce(verifier string) string {
	digest := sha256.Sum256([]byte("zhixun-uaa-id-token:" + verifier))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

func (s *zhixunUAAUserService) LoginWithOIDC(
	ctx context.Context, code, redirectURI string, _ types.TenantProvisioningMode, verifier string,
) (*types.OIDCCallbackResponse, error) {
	if code == "" || verifier == "" || redirectURI != zhixun.UAAEnv("REDIRECT_URI") {
		return nil, errUAACallback
	}
	provider, err := discoverUAA(ctx)
	if err != nil {
		return nil, err
	}
	token, err := provider.exchange(ctx, url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {redirectURI}, "code_verifier": {verifier},
	})
	if err != nil {
		return nil, errUAACallback
	}
	claims, err := s.verifyOIDCIDToken(ctx, provider.oidc, token.IDToken)
	if err != nil || claims["nonce"] != uaaOIDCNonce(verifier) {
		return nil, errUAACallback
	}
	info, err := provider.userInfo(ctx, token.AccessToken)
	if err != nil || claims["sub"] != info.Subject {
		return nil, errUAACallback
	}
	return s.completeUAALogin(ctx, info)
}

func (s *zhixunUAAUserService) Login(ctx context.Context, req *types.LoginRequest) (*types.LoginResponse, error) {
	failed := func(err error) (*types.LoginResponse, error) {
		return &types.LoginResponse{Success: false, Message: err.Error()}, nil
	}
	user, err := s.userRepo.GetUserByEmail(ctx, req.Email)
	if err != nil && !isUserLookupNotFound(err) {
		return failed(errUAADenied)
	}
	if isUAALocalAdmin(user) {
		resp, err := s.userService.Login(ctx, req)
		if err != nil || resp == nil || !resp.Success {
			return failed(errUAADenied)
		}
		return resp, nil
	}
	if strings.HasSuffix(strings.ToLower(req.Email), "@uaa.invalid") {
		return failed(errUAADenied)
	}
	provider, err := discoverUAA(ctx)
	if err != nil {
		return failed(err)
	}
	token, err := provider.exchange(ctx, url.Values{
		"grant_type": {"password"}, "scope": {"openid"},
		"username": {req.Email}, "password": {req.Password},
	})
	if err != nil {
		return failed(err)
	}
	info, err := provider.userInfo(ctx, token.AccessToken)
	if err != nil {
		return failed(err)
	}
	resp, err := s.completeUAALogin(ctx, info)
	if err != nil {
		return failed(err)
	}
	return &types.LoginResponse{
		Success: true, Message: resp.Message, User: resp.User, ActiveTenant: resp.Tenant,
		Memberships: resp.Memberships, Token: resp.Token, RefreshToken: resp.RefreshToken,
	}, nil
}

func isUAALocalAdmin(user *types.User) bool {
	if user == nil || !user.IsSystemAdmin || uaaManagedUser(user) {
		return false
	}
	_, err := bcrypt.Cost([]byte(user.PasswordHash))
	return err == nil
}

func zhixunSetJWTID(user *types.User, claims jwt.MapClaims) {
	if strings.HasPrefix(user.PasswordHash, uaaPasswordPrefix) {
		claims["jti"] = uuid.NewString()
	}
}

func uaaManagedUser(user *types.User) bool {
	return strings.HasPrefix(user.PasswordHash, uaaPasswordPrefix) ||
		(user.Preferences.OidcOnlyLogin != nil && *user.Preferences.OidcOnlyLogin)
}

func (s *zhixunUAAUserService) Register(context.Context, *types.RegisterRequest) (*types.User, error) {
	return nil, errUAAManaged
}

func (s *zhixunUAAUserService) AdminCreateUser(
	context.Context, *types.AdminCreateUserRequest, types.TenantProvisioningMode,
) (*types.User, string, error) {
	return nil, "", errUAAManaged
}

func (s *zhixunUAAUserService) AdminResetPassword(ctx context.Context, userID, newPassword string) error {
	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if uaaManagedUser(user) || strings.HasSuffix(strings.ToLower(user.Email), "@uaa.invalid") {
		return errUAAManaged
	}
	return s.userService.AdminResetPassword(ctx, userID, newPassword)
}

func (s *zhixunUAAUserService) completeUAALogin(ctx context.Context, info uaaUserInfo) (*types.OIDCCallbackResponse, error) {
	if s.store == nil {
		return nil, errUAAConfig
	}
	resp, err := s.syncUAAAccount(ctx, info)
	if errors.Is(err, errUAADenied) {
		return nil, errUAADenied
	}
	if err != nil {
		// Database errors can include parameters. Keep the auth boundary generic.
		logger.Errorf(ctx, "UAA account synchronization failed (%T)", err)
		return nil, errUAAProvider
	}
	return resp, nil
}
