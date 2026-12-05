package service

import (
	"errors"
	"lab-manager/internal/model"
	"time"

	"gorm.io/gorm"
)

var (
	ErrForbidden      = errors.New("没有执行此操作的权限")
	ErrInactive       = errors.New("人员档案不存在或已停用")
	ErrProtectedAdmin = errors.New("请先完成负责人权限移交")
	ErrBound          = errors.New("档案已关联账号，请使用停用操作")
)

type Identity struct {
	ID       uint   `json:"id"`
	Number   string `json:"number"`
	Name     string `json:"name"`
	Inactive bool   `json:"inactive"`
}

func IdentityTable(kind string) (table, number string) {
	switch kind {
	case model.MemberRole:
		return "members", "student_no"
	case model.TeacherRole:
		return "teachers", "staff_no"
	}
	return "", ""
}

func LookupIdentity(db *gorm.DB, kind string, id uint) (Identity, error) {
	var p Identity
	table, number := IdentityTable(kind)
	if table == "" || id == 0 {
		return p, gorm.ErrRecordNotFound
	}
	err := db.Table(table).Select("id, COALESCE("+number+", '') AS number, name, inactive").Where("id = ?", id).Take(&p).Error
	return p, err
}

func CheckIdentity(db *gorm.DB, a model.Account) error {
	if a.IdentityID == nil && a.Role == model.Admin {
		return nil
	}
	if a.IdentityID == nil || (a.Role == model.TeacherRole) != (a.IdentityType == model.TeacherRole) {
		return ErrInactive
	}
	p, err := LookupIdentity(db, a.IdentityType, *a.IdentityID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && p.Inactive) {
		return ErrInactive
	}
	return err
}

func RevokeSessions(tx *gorm.DB, ids ...uint) error {
	return tx.Where("admin_id IN ?", ids).Delete(&model.Session{}).Error
}

func RevokeCode(tx *gorm.DB, kind string, id uint) error {
	return tx.Model(&model.RegistrationCode{}).Where("identity_type = ? AND identity_id = ? AND used_at IS NULL AND revoked_at IS NULL", kind, id).Update("revoked_at", time.Now().UTC()).Error
}

// UpdateIdentityAccess runs in the same transaction as the personnel update.
func UpdateIdentityAccess(tx *gorm.DB, actor model.Account, kind string, before, after Identity) error {
	if before == after {
		return nil
	}
	var a model.Account
	err := tx.Where("identity_type = ? AND identity_id = ?", kind, after.ID).Take(&a).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if a.Role == model.Admin && (after.Inactive || actor.Role != model.Admin) {
		return ErrProtectedAdmin
	}
	if before.Number != after.Number && a.ID != 0 && after.Number == "" {
		return ErrBound
	}
	if err := RevokeCode(tx, kind, after.ID); err != nil {
		return err
	}
	if a.ID == 0 {
		return nil
	}
	if after.Inactive && a.Enabled {
		if err := tx.Model(&a).Update("enabled", false).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.Audit{ActorID: actor.ID, Actor: actor.Username, Role: actor.Role, Action: "disable-with-personnel", Module: "accounts", ObjectID: a.ID, Result: "success"}).Error; err != nil {
			return err
		}
	}
	return RevokeSessions(tx, a.ID)
}

func MigrateAccounts(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.Session{}, &model.LoginLimit{}, &model.Audit{}, &model.Setting{}, &model.RegistrationCode{}); err != nil {
			return err
		}
		if tx.Migrator().HasColumn("admins", "identity_type") {
			return validateAccounts(tx)
		}
		legacy := tx.Migrator().HasTable("admins")
		if legacy {
			if !tx.Migrator().HasColumn("admins", "role") || !tx.Migrator().HasColumn("admins", "member_id") {
				return errors.New("旧账号结构无法确认，请保留数据库并核对原版本")
			}
			var unsupported int64
			if err := tx.Table("admins").Where("role IS NULL OR role NOT IN ('DEFAULT_ADMIN','ASSISTANT')").Count(&unsupported).Error; err != nil {
				return err
			}
			if unsupported != 0 {
				return errors.New("发现无法映射的旧账号角色，请核对旧库后再升级")
			}
		}
		const schema = `CREATE TABLE accounts_migration (
			id INTEGER PRIMARY KEY AUTOINCREMENT, created_at DATETIME, updated_at DATETIME,
			username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL,
			identity_type TEXT, identity_id INTEGER,
			role TEXT NOT NULL CHECK (role IN ('ADMIN','AGENT','TEACHER','MEMBER')),
			enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0,1)),
			must_change_password INTEGER NOT NULL DEFAULT 0 CHECK(must_change_password IN (0,1)),
			last_login_at DATETIME,
			UNIQUE(identity_type, identity_id),
			CHECK (
				(identity_type IS NULL AND identity_id IS NULL AND (role = 'ADMIN' OR (role = 'AGENT' AND enabled = 0)))
				OR (identity_type IS NOT NULL AND identity_id IS NOT NULL AND identity_id > 0 AND
				((identity_type = 'MEMBER' AND role IN ('ADMIN','AGENT','MEMBER')) OR (identity_type = 'TEACHER' AND role = 'TEACHER')))
			),
			CHECK (role <> 'ADMIN' OR enabled = 1)
		)`
		if err := tx.Exec(schema).Error; err != nil {
			return err
		}
		if legacy {
			if err := tx.Exec(`INSERT INTO accounts_migration
				(id, created_at, updated_at, username, password_hash, identity_type, identity_id, role, enabled)
				SELECT id, created_at, updated_at, username, password_hash,
				CASE WHEN member_id IS NOT NULL THEN 'MEMBER' END, member_id,
				CASE role WHEN 'DEFAULT_ADMIN' THEN 'ADMIN' ELSE 'AGENT' END, enabled
				FROM admins`).Error; err != nil {
				return err
			}
			if err := tx.Exec("DROP TABLE admins").Error; err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM sessions").Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("ALTER TABLE accounts_migration RENAME TO admins").Error; err != nil {
			return err
		}
		if err := tx.Exec("CREATE UNIQUE INDEX one_active_admin ON admins(role) WHERE role = 'ADMIN'").Error; err != nil {
			return err
		}
		return validateAccounts(tx)
	})
}

func validateAccounts(tx *gorm.DB) error {
	var broken int64
	err := tx.Table("admins AS a").Where(`(a.identity_type = 'MEMBER' AND NOT EXISTS (
		SELECT 1 FROM members p WHERE p.id = a.identity_id AND (a.enabled = 0 OR p.inactive = 0)))
		OR (a.identity_type = 'TEACHER' AND NOT EXISTS (
		SELECT 1 FROM teachers p WHERE p.id = a.identity_id AND (a.enabled = 0 OR p.inactive = 0)))`).Count(&broken).Error
	if err != nil {
		return err
	}
	if broken != 0 {
		return errors.New("已有账号关联的人员档案无效，请核对旧库")
	}
	return nil
}
