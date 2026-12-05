package zhixun

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type UAARole struct {
	Key         string `json:"key"`
	DisplayName string `json:"display_name"`
}

var uaaRoleCatalogHTTPClient = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type roleCatalogEntry struct {
	items   []UAARole
	expires time.Time
}

var uaaRoleCatalogCache = struct {
	sync.Mutex
	entries map[string]roleCatalogEntry
}{entries: make(map[string]roleCatalogEntry)}

func RoleCatalog(ctx context.Context) ([]UAARole, error) {
	issuer := strings.TrimRight(UAAEnv("ISSUER"), "/")
	clientID, secret := UAAEnv("CLIENT_ID"), UAAEnv("CLIENT_SECRET")
	if !UAAEnabled() || issuer == "" || clientID == "" || secret == "" {
		return nil, nil
	}
	endpoint, err := url.Parse(issuer + "/v1/oidc/client-roles")
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, fmt.Errorf("invalid UAA role catalog URL")
	}
	host := endpoint.Hostname()
	if endpoint.Scheme != "https" && (endpoint.Scheme != "http" ||
		(!strings.EqualFold(host, "localhost") && !net.ParseIP(host).IsLoopback())) {
		return nil, fmt.Errorf("UAA role catalog requires HTTPS or loopback HTTP")
	}

	key := issuer + "|" + clientID
	uaaRoleCatalogCache.Lock()
	cached := uaaRoleCatalogCache.entries[key]
	uaaRoleCatalogCache.Unlock()
	if time.Now().Before(cached.expires) {
		return slices.Clone(cached.items), nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(url.QueryEscape(clientID), url.QueryEscape(secret))
	resp, err := uaaRoleCatalogHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("UAA role catalog returned HTTP %d", resp.StatusCode)
	}

	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("UAA role catalog exceeds 1 MiB")
	}
	var result struct {
		Items []UAARole `json:"items"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	if len(result.Items) > 0 {
		uaaRoleCatalogCache.Lock()
		uaaRoleCatalogCache.entries[key] = roleCatalogEntry{
			items: slices.Clone(result.Items), expires: time.Now().Add(60 * time.Second),
		}
		uaaRoleCatalogCache.Unlock()
	}
	return result.Items, nil
}
