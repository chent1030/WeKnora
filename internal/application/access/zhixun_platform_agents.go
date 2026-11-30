package access

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zhixun"
)

func zhixunDirectKBAllowed(ctx context.Context, caller types.Caller, tenantID uint64) bool {
	platform, err := zhixun.PlatformSource(ctx, tenantID)
	return err == nil && (!platform || (tenantID == caller.TenantID && zhixun.PlatformAdmin(ctx)))
}
