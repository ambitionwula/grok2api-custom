package relational

import (
	"context"
	"strings"
	"time"

	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type BillingUserRepository struct{ db *Database }

func NewBillingUserRepository(db *Database) *BillingUserRepository {
	return &BillingUserRepository{db: db}
}

func (r *BillingUserRepository) List(ctx context.Context, input repository.BillingUserListQuery) ([]billinguser.User, int64, error) {
	query := r.db.db.WithContext(ctx).Model(&billingUserModel{})
	if search := strings.TrimSpace(input.Page.Search); search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(username) LIKE ? OR LOWER(display_name) LIKE ? OR LOWER(remark) LIKE ?", pattern, pattern, pattern)
	}
	switch input.Filter.Status {
	case "active":
		query = query.Where("enabled = ?", true)
	case "disabled":
		query = query.Where("enabled = ?", false)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = applyStableSort(query, input.Page.Sort, map[string]sortSpec{
		"username":  {expression: "LOWER(billing_users.username)", defaultDirection: repository.SortAscending},
		"credit":    {expression: "billing_users.credit_usd_ticks", defaultDirection: repository.SortDescending},
		"createdAt": {expression: "billing_users.created_at", defaultDirection: repository.SortDescending},
	}, sortSpec{expression: "billing_users.created_at", defaultDirection: repository.SortDescending}, "billing_users.id")
	var rows []billingUserModel
	if err := query.Offset(input.Page.Offset).Limit(input.Page.Limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	values := make([]billinguser.User, 0, len(rows))
	for _, row := range rows {
		values = append(values, toBillingUserDomain(row))
	}
	return values, total, nil
}

func (r *BillingUserRepository) Create(ctx context.Context, value billinguser.User) (billinguser.User, error) {
	now := time.Now().UTC()
	row := billingUserModel{
		Username: value.Username, DisplayName: value.DisplayName, Remark: value.Remark, PasswordHash: value.PasswordHash,
		Enabled: value.Enabled, ClientKeyID: value.ClientKeyID, CreditUSDTicks: value.CreditUSDTicks,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := r.db.db.WithContext(ctx).Create(&row).Error; err != nil {
		return billinguser.User{}, mapError(err)
	}
	return toBillingUserDomain(row), nil
}

func (r *BillingUserRepository) Get(ctx context.Context, id uint64) (billinguser.User, error) {
	var row billingUserModel
	if err := r.db.db.WithContext(ctx).First(&row, id).Error; err != nil {
		return billinguser.User{}, mapError(err)
	}
	return toBillingUserDomain(row), nil
}

func (r *BillingUserRepository) GetByUsername(ctx context.Context, username string) (billinguser.User, error) {
	var row billingUserModel
	if err := r.db.db.WithContext(ctx).Where("username = ?", username).First(&row).Error; err != nil {
		return billinguser.User{}, mapError(err)
	}
	return toBillingUserDomain(row), nil
}

func (r *BillingUserRepository) UpdateProfile(ctx context.Context, value billinguser.User) (billinguser.User, error) {
	updates := map[string]any{"display_name": value.DisplayName, "remark": value.Remark, "updated_at": time.Now().UTC()}
	if value.PasswordHash != "" {
		updates["password_hash"] = value.PasswordHash
	}
	result := r.db.db.WithContext(ctx).Model(&billingUserModel{}).Where("id = ?", value.ID).Updates(updates)
	if result.Error != nil {
		return billinguser.User{}, mapError(result.Error)
	}
	if result.RowsAffected == 0 {
		return billinguser.User{}, repository.ErrNotFound
	}
	return r.Get(ctx, value.ID)
}

func (r *BillingUserRepository) UpdateProfileAndRevokeSessions(ctx context.Context, value billinguser.User) (billinguser.User, error) {
	err := r.db.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"display_name": value.DisplayName, "remark": value.Remark, "updated_at": time.Now().UTC()}
		if value.PasswordHash != "" {
			updates["password_hash"] = value.PasswordHash
		}
		result := tx.Model(&billingUserModel{}).Where("id = ?", value.ID).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return repository.ErrNotFound
		}
		return tx.Where("user_id = ?", value.ID).Delete(&billingUserSessionModel{}).Error
	})
	if err != nil {
		return billinguser.User{}, mapError(err)
	}
	return r.Get(ctx, value.ID)
}

type BillingUserSessionRepository struct{ db *Database }

const maxBillingUserSessions = 20

func NewBillingUserSessionRepository(db *Database) *BillingUserSessionRepository {
	return &BillingUserSessionRepository{db: db}
}

func (r *BillingUserSessionRepository) Create(ctx context.Context, value billinguser.Session) (billinguser.Session, error) {
	row := billingUserSessionModel{UserID: value.UserID, RefreshTokenHash: value.RefreshTokenHash, ExpiresAt: value.ExpiresAt, CreatedAt: time.Now().UTC()}
	err := r.db.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := tx.Where("expires_at <= ?", now).Delete(&billingUserSessionModel{}).Error; err != nil {
			return err
		}
		var staleIDs []uint64
		if err := tx.Model(&billingUserSessionModel{}).Where("user_id = ?", value.UserID).Order("created_at DESC, id DESC").Offset(maxBillingUserSessions-1).Pluck("id", &staleIDs).Error; err != nil {
			return err
		}
		if len(staleIDs) > 0 {
			if err := tx.Where("id IN ?", staleIDs).Delete(&billingUserSessionModel{}).Error; err != nil {
				return err
			}
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return billinguser.Session{}, mapError(err)
	}
	return toBillingUserSessionDomain(row), nil
}

func (r *BillingUserSessionRepository) GetByID(ctx context.Context, id uint64) (billinguser.Session, error) {
	var row billingUserSessionModel
	if err := r.db.db.WithContext(ctx).First(&row, id).Error; err != nil {
		return billinguser.Session{}, mapError(err)
	}
	return toBillingUserSessionDomain(row), nil
}

func (r *BillingUserSessionRepository) GetByTokenHash(ctx context.Context, tokenHash string) (billinguser.Session, error) {
	var row billingUserSessionModel
	if err := r.db.db.WithContext(ctx).Where("refresh_token_hash = ?", tokenHash).First(&row).Error; err != nil {
		return billinguser.Session{}, mapError(err)
	}
	return toBillingUserSessionDomain(row), nil
}

func (r *BillingUserSessionRepository) Rotate(ctx context.Context, id uint64, expectedTokenHash, newTokenHash string, expiresAt time.Time) error {
	now := time.Now().UTC()
	result := r.db.db.WithContext(ctx).Model(&billingUserSessionModel{}).
		Where("id = ? AND refresh_token_hash = ? AND expires_at > ?", id, expectedTokenHash, now).
		Updates(map[string]any{"refresh_token_hash": newTokenHash, "expires_at": expiresAt, "last_used_at": &now})
	if result.Error != nil {
		return mapError(result.Error)
	}
	if result.RowsAffected != 1 {
		return repository.ErrConflict
	}
	return nil
}

func (r *BillingUserSessionRepository) Revoke(ctx context.Context, id uint64) error {
	return r.db.db.WithContext(ctx).Delete(&billingUserSessionModel{}, id).Error
}

func (r *BillingUserSessionRepository) RevokeAllByUser(ctx context.Context, userID uint64) error {
	return r.db.db.WithContext(ctx).Where("user_id = ?", userID).Delete(&billingUserSessionModel{}).Error
}

func (r *BillingUserRepository) SetEnabled(ctx context.Context, id uint64, enabled bool) (billinguser.User, billinguser.BillingSnapshot, error) {
	var user billingUserModel
	var key clientKeyModel
	err := r.db.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, id).Error; err != nil {
			return mapError(err)
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&key, user.ClientKeyID).Error; err != nil {
			return mapError(err)
		}
		keyEnabled := enabled && user.CreditUSDTicks > key.BilledUsageUSDTicks+key.ReservedUsageUSDTicks
		if err := tx.Model(&clientKeyModel{}).Where("id = ?", key.ID).Updates(map[string]any{"enabled": keyEnabled, "updated_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		if err := tx.Model(&billingUserModel{}).Where("id = ?", id).Updates(map[string]any{"enabled": enabled, "updated_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		if !enabled {
			if err := tx.Where("user_id = ?", id).Delete(&billingUserSessionModel{}).Error; err != nil {
				return err
			}
		}
		user.Enabled = enabled
		key.Enabled = keyEnabled
		return nil
	})
	if err != nil {
		return billinguser.User{}, billinguser.BillingSnapshot{}, err
	}
	return toBillingUserDomain(user), toBillingSnapshot(key), nil
}

func (r *BillingUserRepository) AdjustCredit(ctx context.Context, id uint64, deltaUSDTicks int64) (billinguser.User, billinguser.BillingSnapshot, error) {
	var user billingUserModel
	var key clientKeyModel
	err := r.db.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, id).Error; err != nil {
			return mapError(err)
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&key, user.ClientKeyID).Error; err != nil {
			return mapError(err)
		}
		if deltaUSDTicks > 0 && user.CreditUSDTicks > billinguser.MaxCreditUSDTicks-deltaUSDTicks {
			return repository.ErrLimitExceeded
		}
		if deltaUSDTicks < 0 && (deltaUSDTicks == -1<<63 || user.CreditUSDTicks < -deltaUSDTicks) {
			return repository.ErrLimitExceeded
		}
		newCredit := user.CreditUSDTicks + deltaUSDTicks
		if key.BilledUsageUSDTicks > billinguser.MaxCreditUSDTicks || key.ReservedUsageUSDTicks > billinguser.MaxCreditUSDTicks-key.BilledUsageUSDTicks {
			return repository.ErrLimitExceeded
		}
		committed := key.BilledUsageUSDTicks + key.ReservedUsageUSDTicks
		if newCredit < 0 || newCredit < committed {
			return repository.ErrLimitExceeded
		}
		keyEnabled := user.Enabled && newCredit > committed
		now := time.Now().UTC()
		if err := tx.Model(&billingUserModel{}).Where("id = ?", id).Updates(map[string]any{"credit_usd_ticks": newCredit, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Model(&clientKeyModel{}).Where("id = ?", key.ID).Updates(map[string]any{"billing_limit_usd_ticks": newCredit, "enabled": keyEnabled, "updated_at": now}).Error; err != nil {
			return err
		}
		user.CreditUSDTicks = newCredit
		user.UpdatedAt = now
		key.BillingLimitUSDTicks = newCredit
		key.Enabled = keyEnabled
		return nil
	})
	if err != nil {
		return billinguser.User{}, billinguser.BillingSnapshot{}, err
	}
	return toBillingUserDomain(user), toBillingSnapshot(key), nil
}

func (r *BillingUserRepository) Delete(ctx context.Context, id uint64) error {
	result := r.db.db.WithContext(ctx).Delete(&billingUserModel{}, id)
	if result.Error != nil {
		return mapError(result.Error)
	}
	if result.RowsAffected == 0 {
		return repository.ErrNotFound
	}
	return nil
}

func toBillingUserDomain(value billingUserModel) billinguser.User {
	return billinguser.User{
		ID: value.ID, Username: value.Username, DisplayName: value.DisplayName, Remark: value.Remark, PasswordHash: value.PasswordHash,
		Enabled: value.Enabled, ClientKeyID: value.ClientKeyID, CreditUSDTicks: value.CreditUSDTicks,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt,
	}
}

func toBillingSnapshot(value clientKeyModel) billinguser.BillingSnapshot {
	return billinguser.BillingSnapshot{
		ClientKeyID: value.ID, Prefix: value.Prefix, BilledUsageUSDTicks: value.BilledUsageUSDTicks,
		ReservedUsageUSDTicks: value.ReservedUsageUSDTicks, LastUsedAt: value.LastUsedAt,
	}
}

func toBillingUserSessionDomain(value billingUserSessionModel) billinguser.Session {
	return billinguser.Session{ID: value.ID, UserID: value.UserID, RefreshTokenHash: value.RefreshTokenHash, ExpiresAt: value.ExpiresAt, LastUsedAt: value.LastUsedAt, CreatedAt: value.CreatedAt}
}
