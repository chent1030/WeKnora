package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"gorm.io/gorm"
)

type zhixunPlatformAgents = zhixun.PlatformAgents

func NewZhixunAgentShareService(
	db *gorm.DB,
	shareRepo interfaces.AgentShareRepository,
	disabledRepo interfaces.TenantDisabledSharedAgentRepository,
	orgRepo interfaces.OrganizationRepository,
	agentRepo interfaces.CustomAgentRepository,
	userRepo interfaces.UserRepository,
	webSearchProviderRepo interfaces.WebSearchProviderRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
) interfaces.AgentShareService {
	s := NewAgentShareService(shareRepo, disabledRepo, orgRepo, agentRepo, userRepo, webSearchProviderRepo, kbRepo).(*agentShareService)
	s.zhixunAgents = zhixun.NewPlatformAgents(db)
	return s
}

func (s *agentShareService) ZhixunPlatformAgents() *zhixun.PlatformAgents {
	return s.zhixunAgents
}

func (s *agentShareService) zhixunSharedAgent(ctx context.Context, tenantID uint64, id string, sources []uint64) (*types.CustomAgent, bool, error) {
	var source uint64
	if len(sources) != 0 {
		source = sources[0]
	}
	agent, handled, err := s.zhixunAgents.Resolve(ctx, tenantID, id, source)
	if err != nil {
		return nil, handled, ErrAgentSharePermission
	}
	return agent, handled, nil
}

func (s *agentShareService) zhixunOrgShareAllowed(ctx context.Context, source uint64) bool {
	platform, err := s.zhixunAgents.Tenant(ctx)
	return err == nil && (platform == 0 || source != platform)
}

func (s *agentShareService) zhixunFilterOrgShares(ctx context.Context, shares []*types.AgentShare) ([]*types.AgentShare, error) {
	platform, err := s.zhixunAgents.Tenant(ctx)
	if err != nil || platform == 0 {
		return shares, err
	}
	filtered := make([]*types.AgentShare, 0, len(shares))
	for _, share := range shares {
		if share != nil && share.SourceTenantID != platform {
			filtered = append(filtered, share)
		}
	}
	return filtered, nil
}

func (s *agentShareService) zhixunOrgShares(ctx context.Context, orgID string) ([]*types.AgentShare, error) {
	shares, err := s.shareRepo.ListByOrganization(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return s.zhixunFilterOrgShares(ctx, shares)
}
