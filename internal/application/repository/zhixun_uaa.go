package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ZhixunUAAStore owns UAA-specific persistence and its transaction boundary.
type ZhixunUAAStore struct {
	db *gorm.DB
}

func NewZhixunUAAStore(db *gorm.DB) *ZhixunUAAStore {
	return &ZhixunUAAStore{db: db}
}

func (r *userRepository) ZhixunUAAStore() *ZhixunUAAStore {
	return NewZhixunUAAStore(r.db)
}

// Transaction keeps provisioning and session issuance atomic. Statement logging
// is disabled for this transaction because token inserts carry bearer secrets.
func (s *ZhixunUAAStore) Transaction(ctx context.Context, fn func(*gorm.DB) error) error {
	if s.db.Dialector.Name() != "postgres" {
		return errors.New("UAA requires PostgreSQL")
	}
	return s.db.WithContext(ctx).Session(&gorm.Session{
		Logger: logger.Default.LogMode(logger.Silent),
	}).Transaction(fn)
}

// ListUserRoleKeys returns the latest UAA project roles for an account.
func (s *ZhixunUAAStore) ListUserRoleKeys(ctx context.Context, userID string) ([]string, error) {
	keys := []string{}
	err := s.db.WithContext(ctx).Table("zx_user_roles").Where("user_id = ?", userID).
		Order("role_key").Pluck("role_key", &keys).Error
	return keys, err
}
