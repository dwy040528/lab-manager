package handler

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

var errRegistration = errors.New("身份信息或注册码无效，请核对后再试")

const codeDuration = 24 * time.Hour

func (s *Server) register(c *gin.Context) {
	if !s.requestOrigin(c) {
		securityError(c, service.ErrForbidden)
		return
	}
	var req struct {
		IdentityType, Number, Name, Code, Username, Password, ConfirmPassword string
	}
	if err := readJSON(c, &req); err != nil {
		securityError(c, err)
		return
	}
	table, number := service.IdentityTable(req.IdentityType)
	req.Number, req.Name, req.Username = strings.TrimSpace(req.Number), strings.TrimSpace(req.Name), strings.TrimSpace(req.Username)
	if table == "" || req.Number == "" || req.Name == "" || req.Username == "" || len(req.Number) > 128 ||
		len(req.Name) > 256 || len(req.Code) != 32 || len(req.Username) > 128 || req.Password != req.ConfirmPassword ||
		!service.ValidPassword(req.Password) {
		securityError(c, errors.New("请填写有效的身份信息和注册码。密码至少 10 个字符且最多 72 字节，两次输入须一致"))
		return
	}
	if err := s.reserveAttempt(c, "register", req.IdentityType+":"+req.Number, 20, 5); err != nil {
		securityError(c, err)
		return
	}
	find := func(db *gorm.DB) (service.Identity, model.RegistrationCode, error) {
		var p service.Identity
		var code model.RegistrationCode
		err := db.Table(table).Select("id, name, inactive").
			Where(number+" = ? AND name = ? AND inactive = 0", req.Number, req.Name).Take(&p).Error
		if err == nil {
			err = db.Where("identity_type = ? AND identity_id = ? AND digest = ? AND used_at IS NULL AND revoked_at IS NULL AND julianday(expires_at) > julianday(?)",
				req.IdentityType, p.ID, digest(req.Code), time.Now().UTC()).Take(&code).Error
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = errRegistration
		}
		return p, code, err
	}
	if _, _, err := find(s.Service.DB); err != nil {
		securityError(c, err)
		return
	}
	hash, err := service.PasswordHash(req.Password)
	if err != nil {
		securityError(c, err)
		return
	}
	err = s.Service.DB.Transaction(func(tx *gorm.DB) error {
		p, code, err := find(tx)
		if err != nil {
			return err
		}
		var linked int64
		if err := tx.Model(&model.Account{}).Where("identity_type = ? AND identity_id = ?", req.IdentityType, p.ID).Count(&linked).Error; err != nil {
			return err
		}
		if linked != 0 {
			return errRegistration
		}
		now := time.Now().UTC()
		used := tx.Model(&model.RegistrationCode{}).Where("id = ? AND digest = ? AND used_at IS NULL AND revoked_at IS NULL AND julianday(expires_at) > julianday(?)",
			code.ID, code.Digest, now).Update("used_at", now)
		if used.Error != nil {
			return used.Error
		}
		if used.RowsAffected != 1 {
			return errRegistration
		}
		a := model.Account{Username: req.Username, PasswordHash: hash, Role: req.IdentityType, IdentityType: req.IdentityType, IdentityID: &p.ID, Enabled: true}
		if err := tx.Create(&a).Error; err != nil {
			return accountConflict(err)
		}
		return tx.Create(&model.Audit{ActorID: a.ID, Actor: a.Username, Role: a.Role, Module: "accounts", Action: "register", ObjectID: a.ID, Result: "success"}).Error
	})
	if err != nil {
		securityError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(201, gin.H{"ok": true})
}

type registrationPerson struct {
	service.Identity
	CodeID    *uint      `json:"codeId"`
	ExpiresAt *time.Time `json:"expiresAt"`
	AccountID *uint      `json:"accountId"`
}

func (s *Server) listRegistrationPeople(c *gin.Context) {
	kind := c.Query("identityType")
	table, number := service.IdentityTable(kind)
	if table == "" {
		securityError(c, errFormat)
		return
	}
	if actor(c).Role == model.Agent && kind != model.MemberRole {
		securityError(c, service.ErrForbidden)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	page = min(100000, max(1, page))
	query := s.Service.DB.Table(table+" p").
		Joins("LEFT JOIN admins a ON a.identity_type = ? AND a.identity_id = p.id", kind).
		Joins("LEFT JOIN registration_codes r ON r.identity_type = ? AND r.identity_id = p.id AND r.used_at IS NULL AND r.revoked_at IS NULL AND julianday(r.expires_at) > julianday(?)", kind, time.Now().UTC())
	if actor(c).Role == model.Agent || c.Query("eligible") == "true" {
		query = query.Where("a.id IS NULL AND p.inactive = 0 AND p." + number + " <> ''")
	}
	if term := strings.TrimSpace(c.Query("q")); term != "" {
		query = query.Where("(p.name LIKE ? OR p."+number+" LIKE ?)", "%"+term+"%", "%"+term+"%")
	}
	var rows = []registrationPerson{}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.Status(500)
		return
	}
	if err := query.Select("p.id, p.name, COALESCE(p." + number + ", '') number, p.inactive, r.id code_id, r.expires_at, a.id account_id").
		Order("p.id DESC").Limit(20).Offset((page - 1) * 20).Scan(&rows).Error; err != nil {
		c.Status(500)
		return
	}
	c.JSON(200, gin.H{"items": rows, "total": total})
}

func (s *Server) registrationCode(c *gin.Context) {
	kind, id := c.Param("identityType"), idParam(c)
	table, _ := service.IdentityTable(kind)
	if table == "" || id == 0 {
		securityError(c, errFormat)
		return
	}
	issue := c.Request.Method == "POST"
	entry := &model.Audit{Module: "registration-codes", Action: "revoke-" + kind, ObjectID: id}
	var raw string
	var expiry time.Time
	if issue {
		var err error
		raw, err = secret(24)
		if err != nil {
			c.Status(500)
			return
		}
		entry.Action = "issue-" + kind
	}
	err := s.write(c, entry, func(tx *gorm.DB, a model.Account) error {
		if a.Role == model.Agent && kind != model.MemberRole {
			return service.ErrForbidden
		}
		p, err := service.LookupIdentity(tx, kind, id)
		if err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.Account{}).Where("identity_type = ? AND identity_id = ?", kind, id).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 || p.Inactive || p.Number == "" {
			return errConflict
		}
		if !issue {
			return service.RevokeCode(tx, kind, id)
		}
		expiry = time.Now().UTC().Add(codeDuration)
		var code model.RegistrationCode
		err = tx.Where("identity_type = ? AND identity_id = ?", kind, id).Take(&code).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if code.ID != 0 {
			entry.Before = snapshot(code)
		}
		code.IdentityType, code.IdentityID, code.CreatedBy = kind, id, a.ID
		code.Digest, code.ExpiresAt, code.UsedAt, code.RevokedAt = digest(raw), expiry, nil, nil
		if err := tx.Save(&code).Error; err != nil {
			return err
		}
		entry.After = snapshot(code)
		return nil
	})
	if err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true, "code": raw, "expiresAt": expiry})
}
