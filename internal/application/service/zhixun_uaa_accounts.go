package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const uaaIdentityProvider = "uaa"

type uaaExternalIdentity struct {
	Provider    string
	Subject     string
	UserID      string
	UAATenantID *string `gorm:"column:uaa_tenant_id"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type uaaRole struct {
	UserID   string
	TenantID *uint64
	RoleKey  string
	SyncedAt time.Time
}

func (s *zhixunUAAUserService) syncUAAAccount(
	ctx context.Context, info uaaUserInfo,
) (*types.OIDCCallbackResponse, error) {
	var response *types.OIDCCallbackResponse
	err := s.store.Transaction(ctx, func(tx *gorm.DB) error {
		// A subject lock protects both existing rows and the first login,
		// when there is no identity row to lock yet.
		if err := lockUAAKey(tx, "zx:uaa:subject:"+info.Subject); err != nil {
			return err
		}
		identity := uaaExternalIdentity{Provider: uaaIdentityProvider, Subject: info.Subject}
		err := tx.Table("zx_external_identities").
			Where("provider = ? AND subject = ?", identity.Provider, identity.Subject).Take(&identity).Error
		isNew := errors.Is(err, gorm.ErrRecordNotFound)
		if err != nil && !isNew {
			return err
		}
		var user *types.User
		if !isNew {
			user = &types.User{}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(user, "id = ?", identity.UserID).Error; err != nil {
				return err
			}
			if !user.IsActive {
				return errUAADenied
			}
		}

		var tenantKey *string
		if info.TenantID != "" || info.PlatformAdmin {
			tenantKey = &info.TenantID
		}
		tenant, err := s.ensureUAATenant(ctx, tx, tenantKey)
		if err != nil {
			return err
		}
		var tenantID *uint64
		if tenant != nil {
			tenantID = &tenant.ID
		}
		if isNew {
			user, err = createUAAUser(tx, info, tenantID)
			if err != nil {
				return err
			}
			identity.UserID = user.ID
			identity.UAATenantID = tenantKey
			if err := tx.Table("zx_external_identities").Create(&identity).Error; err != nil {
				return err
			}
		} else {
			if err := syncUAAIdentity(tx, user, identity, tenantKey, tenantID, info.PlatformAdmin); err != nil {
				return err
			}
		}

		if tenant != nil {
			role := types.TenantRoleViewer
			adminRole := zhixun.UAAEnv("TENANT_ADMIN_ROLE")
			if adminRole == "" {
				adminRole = "weknora_tenant_admin"
			}
			if info.PlatformAdmin || slices.Contains(info.Roles, adminRole) {
				role = types.TenantRoleAdmin
			}
			if err := ensureUAAMember(tx, user.ID, tenant.ID, role); err != nil {
				return err
			}
		}
		if err := replaceUAARoles(tx, user.ID, tenantID, info.Roles); err != nil {
			return err
		}

		signingService := &userService{tokenRepo: apprepo.NewAuthTokenRepository(tx)}
		access, refresh, err := signingService.generateTokensForTenant(ctx, user, user.TenantID)
		if err != nil {
			return err
		}
		response = &types.OIDCCallbackResponse{
			Success: true, Message: "登录成功", User: user, Tenant: tenant,
			Token: access, RefreshToken: refresh, IsNewUser: isNew,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	response.Memberships = s.buildMembershipsForUser(ctx, response.User, response.Tenant)
	return response, nil
}

func lockUAAKey(tx *gorm.DB, key string) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", key).Error
}

func mappedUAATenantID(tx *gorm.DB, key string) (uint64, error) {
	var id uint64
	err := tx.Raw("SELECT tenant_id FROM zx_uaa_tenants WHERE uaa_tenant_id = ?", key).Scan(&id).Error
	return id, err
}

func (s *zhixunUAAUserService) ensureUAATenant(
	ctx context.Context, tx *gorm.DB, key *string,
) (*types.Tenant, error) {
	if key == nil {
		return nil, nil
	}
	tenants := NewTenantService(apprepo.NewTenantRepository(tx), apprepo.NewStorageBackendRepository(tx), s.systemSettingSvc)
	id, err := mappedUAATenantID(tx, *key)
	if err != nil {
		return nil, err
	}
	if id != 0 {
		return tenants.GetTenantByID(ctx, id)
	}
	// Distinct subjects can concurrently encounter the same new UAA tenant.
	if err := lockUAAKey(tx, "zx:uaa:tenant:"+*key); err != nil {
		return nil, err
	}
	id, err = mappedUAATenantID(tx, *key)
	if err != nil {
		return nil, err
	}
	if id != 0 {
		return tenants.GetTenantByID(ctx, id)
	}
	name := *key
	if name == "" {
		name = zhixun.UAAEnv("PLATFORM_TENANT_NAME")
		if name == "" {
			name = "智询平台"
		}
	}
	var tenant *types.Tenant
	if *key == "" {
		var matches []types.Tenant
		err := tx.Where("name = ? AND status = ?", name, "active").
			Where("NOT EXISTS (SELECT 1 FROM zx_uaa_tenants WHERE tenant_id = tenants.id)").
			Limit(2).Find(&matches).Error
		if err != nil {
			return nil, err
		}
		if len(matches) > 1 {
			return nil, errors.New("multiple workspaces match the UAA platform tenant name")
		}
		if len(matches) == 1 {
			tenant = &matches[0]
		}
	}
	if tenant == nil {
		tenant, err = tenants.CreateTenant(ctx, &types.Tenant{Name: name})
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Exec("INSERT INTO zx_uaa_tenants (uaa_tenant_id, tenant_id) VALUES (?, ?)", *key, tenant.ID).Error; err != nil {
		return nil, err
	}
	return tenant, nil
}

func createUAAUser(tx *gorm.DB, info uaaUserInfo, tenantID *uint64) (*types.User, error) {
	base := strings.TrimSpace(info.PreferredUsername)
	if base == "" {
		base = strings.TrimSpace(info.Name)
	}
	if base == "" {
		base = "uaa-user"
	}
	baseRunes := []rune(base)
	if len(baseRunes) > 80 {
		base = string(baseRunes[:80])
	}

	random, err := generateRandomString(32)
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	placeholder := id + "@uaa.invalid"
	email := strings.TrimSpace(info.Email)
	if email == "" || len([]rune(email)) > 255 || strings.HasSuffix(strings.ToLower(email), "@uaa.invalid") {
		email = placeholder
	}
	oidcOnly := true
	for attempt := 0; attempt < 10; attempt++ {
		username := base
		if attempt > 0 {
			username = fmt.Sprintf("%s-%s-%d", base, id[:8], attempt)
		}
		user := &types.User{
			ID: id, Username: username, Email: email, PasswordHash: uaaPasswordPrefix + random,
			IsActive: true, IsSystemAdmin: info.PlatformAdmin, CanAccessAllTenants: info.PlatformAdmin,
			Preferences: types.UserPreferences{OidcOnlyLogin: &oidcOnly},
		}
		query := tx.Clauses(clause.OnConflict{DoNothing: true})
		if tenantID == nil {
			query = query.Omit("tenant_id")
		} else {
			user.TenantID = *tenantID
		}
		res := query.Create(user)
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 1 {
			return user, nil
		}
		if email != placeholder {
			// Include soft-deleted accounts: the DB's email uniqueness is global.
			var matches int64
			if err := tx.Unscoped().Model(&types.User{}).Where("email = ?", email).Count(&matches).Error; err != nil {
				return nil, err
			}
			if matches != 0 {
				email = placeholder
			}
		}
	}
	return nil, errors.New("could not allocate a unique UAA account")
}

func syncUAAIdentity(
	tx *gorm.DB, user *types.User, identity uaaExternalIdentity, key *string, tenantID *uint64, platformAdmin bool,
) error {
	changedTenant := !sameUAATenant(identity.UAATenantID, key)
	lostPrivilege := !platformAdmin && (user.IsSystemAdmin || user.CanAccessAllTenants)
	now := time.Now()
	if changedTenant && identity.UAATenantID != nil {
		oldTenant, err := mappedUAATenantID(tx, *identity.UAATenantID)
		if err != nil {
			return err
		}
		if oldTenant != 0 {
			if err := tx.Model(&types.TenantMember{}).
				Where("user_id = ? AND tenant_id = ?", user.ID, oldTenant).
				Updates(map[string]any{"status": types.TenantMemberStatusSuspended, "updated_at": now}).Error; err != nil {
				return err
			}
		}
	}
	if changedTenant || lostPrivilege {
		if err := apprepo.NewAuthTokenRepository(tx).RevokeTokensByUserID(tx.Statement.Context, user.ID); err != nil {
			return err
		}
		user.Preferences.LastActiveTenantID = nil
	}
	user.TenantID = 0
	if tenantID != nil {
		user.TenantID = *tenantID
	}
	user.IsSystemAdmin = platformAdmin
	user.CanAccessAllTenants = platformAdmin
	oidcOnly := true
	user.Preferences.OidcOnlyLogin = &oidcOnly
	if err := tx.Model(user).Updates(map[string]any{
		"tenant_id": tenantID, "is_system_admin": platformAdmin, "can_access_all_tenants": platformAdmin,
		"preferences": user.Preferences,
	}).Error; err != nil {
		return err
	}
	return tx.Table("zx_external_identities").Where("provider = ? AND subject = ?", identity.Provider, identity.Subject).
		Updates(map[string]any{"uaa_tenant_id": key, "updated_at": now}).Error
}

func sameUAATenant(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ensureUAAMember applies UAA's current role even to existing or suspended rows.
func ensureUAAMember(tx *gorm.DB, userID string, tenantID uint64, role types.TenantRole) error {
	member := &types.TenantMember{
		UserID: userID, TenantID: tenantID, Role: role, Status: types.TenantMemberStatusActive, JoinedAt: time.Now(),
	}
	return tx.Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "user_id"}, {Name: "tenant_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Eq{Column: "deleted_at", Value: nil}}},
		DoUpdates:   clause.AssignmentColumns([]string{"role", "status", "updated_at"}),
	}).Create(member).Error
}

func replaceUAARoles(tx *gorm.DB, userID string, tenantID *uint64, roles []string) error {
	if err := tx.Exec("DELETE FROM zx_user_roles WHERE user_id = ?", userID).Error; err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(roles))
	rows := make([]uaaRole, 0, len(roles))
	now := time.Now()
	for _, key := range roles {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			rows = append(rows, uaaRole{UserID: userID, TenantID: tenantID, RoleKey: key, SyncedAt: now})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Table("zx_user_roles").Create(&rows).Error
}
