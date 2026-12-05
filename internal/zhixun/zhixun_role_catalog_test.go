package zhixun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRoleCatalog(t *testing.T) {
	const clientID, secret = "zhixun+test", "test+secret:%"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/oidc/client-roles" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		id, password, ok := r.BasicAuth()
		if !ok || id != url.QueryEscape(clientID) || password != url.QueryEscape(secret) {
			t.Error("unexpected Basic credentials")
		}
		if requests.Add(1) == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"key":"quality","display_name":"Quality"}]}`))
	}))
	defer server.Close()

	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ISSUER", server.URL)
	t.Setenv("ZHIXUN_UAA_CLIENT_ID", clientID)
	t.Setenv("ZHIXUN_UAA_CLIENT_SECRET", "")
	ctx := context.Background()
	items, err := RoleCatalog(ctx)
	require.NoError(t, err)
	require.Nil(t, items)
	require.Zero(t, requests.Load())

	t.Setenv("ZHIXUN_UAA_CLIENT_SECRET", secret)
	want := []UAARole{{Key: "quality", DisplayName: "Quality"}}
	for range 2 {
		items, err = RoleCatalog(ctx)
		require.NoError(t, err)
		require.Equal(t, want, items)
	}
	require.EqualValues(t, 1, requests.Load())

	key := server.URL + "|" + clientID
	uaaRoleCatalogCache.Lock()
	cached := uaaRoleCatalogCache.entries[key]
	cached.expires = time.Now().Add(-time.Second)
	uaaRoleCatalogCache.entries[key] = cached
	uaaRoleCatalogCache.Unlock()
	t.Cleanup(func() {
		uaaRoleCatalogCache.Lock()
		delete(uaaRoleCatalogCache.entries, key)
		uaaRoleCatalogCache.Unlock()
	})

	items, err = RoleCatalog(ctx)
	require.ErrorContains(t, err, "503")
	require.Nil(t, items)
	items, err = RoleCatalog(ctx)
	require.NoError(t, err)
	require.Equal(t, want, items)
	require.EqualValues(t, 3, requests.Load())
}
