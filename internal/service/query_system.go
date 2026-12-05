package service

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"lab-manager/internal/model"
)

type AccountQuery struct {
	PageQuery
	Username      string   `form:"username" binding:"max=128"`
	Name          string   `form:"name" binding:"max=160"`
	Number        string   `form:"identityNumber" binding:"max=128"`
	IdentityType  string   `form:"identityType" binding:"omitempty,oneof=MEMBER TEACHER UNBOUND"`
	Roles         []string `form:"role" binding:"max=4,dive,oneof=ADMIN AGENT TEACHER MEMBER"`
	Status        string   `form:"status" binding:"omitempty,oneof=ACTIVE DISABLED"`
	Eligible      bool     `form:"eligible"`
	CreatedFrom   string   `form:"createdFrom" binding:"max=40"`
	CreatedBefore string   `form:"createdBefore" binding:"max=40"`
	LoginFrom     string   `form:"loginFrom" binding:"max=40"`
	LoginBefore   string   `form:"loginBefore" binding:"max=40"`
}

func (f AccountQuery) Filter(q *gorm.DB) (*gorm.DB, error) {
	q = QueryText(q, "admins.username", f.Username)
	q = QueryText(q, "COALESCE(m.name,t.name,'')", f.Name)
	q = QueryText(q, "COALESCE(m.student_no,t.staff_no,'')", f.Number)
	if f.IdentityType == "UNBOUND" {
		q = q.Where("admins.identity_type IS NULL")
	} else if f.IdentityType != "" {
		q = q.Where("admins.identity_type = ?", f.IdentityType)
	}
	q = QuerySet(q, "admins.role IN ?", f.Roles)
	if f.Status != "" {
		q = q.Where("admins.enabled = ?", f.Status == "ACTIVE")
	}
	if f.Eligible {
		q = q.Where("admins.role IN ? AND admins.enabled = 1 AND admins.must_change_password = 0 AND m.inactive = 0", []string{model.MemberRole, model.Agent})
	}
	q, err := QueryDates(q, "admins.created_at", f.CreatedFrom, f.CreatedBefore, true)
	if err != nil {
		return nil, err
	}
	return QueryDates(q, "admins.last_login_at", f.LoginFrom, f.LoginBefore, true)
}

type AuditQuery struct {
	PageQuery
	Actor         string   `form:"actor" binding:"max=128"`
	Module        string   `form:"module" binding:"max=64"`
	Action        string   `form:"action" binding:"max=64"`
	Roles         []string `form:"role" binding:"max=4,dive,oneof=ADMIN AGENT TEACHER MEMBER"`
	Result        string   `form:"result" binding:"omitempty,oneof=success failure"`
	ObjectID      *uint    `form:"objectId"`
	CreatedFrom   string   `form:"createdFrom" binding:"max=40"`
	CreatedBefore string   `form:"createdBefore" binding:"max=40"`
}

func (f AuditQuery) Filter(db *gorm.DB) (*gorm.DB, error) {
	q := QueryText(db.Model(&model.Audit{}), "audits.actor", f.Actor)
	q = QueryText(q, "audits.module", f.Module)
	q = QueryText(q, "audits.action", f.Action)
	q = QuerySet(q, "audits.role IN ?", f.Roles)
	if f.Result != "" {
		q = q.Where("audits.result = ?", f.Result)
	}
	if f.ObjectID != nil {
		q = q.Where("audits.object_id = ?", *f.ObjectID)
	}
	return QueryDates(q, "audits.created_at", f.CreatedFrom, f.CreatedBefore, true)
}

type RegistrationQuery struct {
	PageQuery
	IdentityType  string `form:"identityType" binding:"required,oneof=MEMBER TEACHER"`
	Q             string `form:"q" binding:"max=160"`
	Status        string `form:"status" binding:"omitempty,oneof=UNISSUED ISSUED REGISTERED"`
	Inactive      *bool  `form:"inactive"`
	Eligible      bool   `form:"eligible"`
	ExpiresFrom   string `form:"expiresFrom" binding:"max=40"`
	ExpiresBefore string `form:"expiresBefore" binding:"max=40"`
}

func (f RegistrationQuery) Filter(db *gorm.DB, a model.Account) (*gorm.DB, string, error) {
	if a.Role == model.Agent && f.IdentityType != model.MemberRole {
		return nil, "", ErrForbidden
	}
	table, number := IdentityTable(f.IdentityType)
	q := db.Table(table+" p").
		Joins("LEFT JOIN admins a ON a.identity_type = ? AND a.identity_id = p.id", f.IdentityType).
		Joins("LEFT JOIN registration_codes r ON r.identity_type = ? AND r.identity_id = p.id AND r.used_at IS NULL AND r.revoked_at IS NULL AND julianday(r.expires_at) > julianday(?)", f.IdentityType, time.Now().UTC())
	if a.Role == model.Agent || f.Eligible {
		q = q.Where("a.id IS NULL AND p.inactive = 0 AND p." + number + " <> ''")
	}
	if strings.TrimSpace(f.Q) != "" {
		pattern := QueryPattern(f.Q)
		q = q.Where("(p.name LIKE ? ESCAPE '!' OR p."+number+" LIKE ? ESCAPE '!')", pattern, pattern)
	}
	switch f.Status {
	case "UNISSUED":
		q = q.Where("a.id IS NULL AND r.id IS NULL")
	case "ISSUED":
		q = q.Where("a.id IS NULL AND r.id IS NOT NULL")
	case "REGISTERED":
		q = q.Where("a.id IS NOT NULL")
	}
	q = QueryBool(q, "p.inactive = ?", f.Inactive)
	q, err := QueryDates(q, "r.expires_at", f.ExpiresFrom, f.ExpiresBefore, true)
	return q, number, err
}

type DictionaryItemQuery struct {
	PageQuery
	Label   string `form:"label" binding:"max=160"`
	Value   string `form:"value" binding:"max=160"`
	Enabled *bool  `form:"enabled"`
}

func (f DictionaryItemQuery) Filter(q *gorm.DB) *gorm.DB {
	q = QueryText(q, "dictionary_items.label", f.Label)
	q = QueryText(q, "dictionary_items.value", f.Value)
	return QueryBool(q, "dictionary_items.enabled = ?", f.Enabled)
}
