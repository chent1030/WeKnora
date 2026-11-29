package middleware

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestZhixunUAASuspendedHomeMembershipCannotBecomeOwner(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	memberService := newFakeMemberService()
	user := &types.User{ID: "managed-user", TenantID: 42}
	memberService.members[memberKey(user.ID, 42)] = &types.TenantMember{
		UserID: user.ID, TenantID: 42, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusSuspended,
	}
	role, ok := resolveTenantRole(context.Background(), memberService, user, 42, false, cfgWithRBAC(false))
	if ok || role != "" || len(memberService.addCalls) != 0 {
		t.Fatalf("suspended UAA membership granted role %q (ok=%t, writes=%d)", role, ok, len(memberService.addCalls))
	}
}

func TestZhixunUAALoggingSkipsCredentialBodies(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	if !skipsBodyLogging("/api/v1/auth/login") {
		t.Fatal("request logger would capture UAA passwords and session tokens")
	}
	t.Setenv("ZHIXUN_POLICY_ENABLED", "false")
	if skipsBodyLogging("/api/v1/auth/login") {
		t.Fatal("disabled policy must preserve upstream body logging behavior")
	}
}
