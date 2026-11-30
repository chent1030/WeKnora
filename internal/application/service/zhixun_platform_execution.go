package service

import (
	"context"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zhixun"
)

func zhixunFollowUpsScope(ctx context.Context, message *types.Message) error {
	if err := zhixun.CheckPlatformQA(ctx, message.AgentID, message.AgentTenantID); err != nil {
		return apperrors.NewForbiddenError("平台智能体授权已失效")
	}
	return nil
}

func zhixunSandboxScope(ctx context.Context, owner uint64, configID string) error {
	return zhixun.CheckPlatformSandbox(ctx, owner, configID)
}
