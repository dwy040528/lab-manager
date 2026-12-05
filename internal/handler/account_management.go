package handler

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

func snapshot(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func mutationResult(c *gin.Context, err error) {
	if err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) changePassword(c *gin.Context) {
	var req struct{ CurrentPassword, Password string }
	if err := readJSON(c, &req); err != nil {
		securityError(c, err)
		return
	}
	a := actor(c)
	if err := s.reserveAttempt(c, "password", a.Username, 20, 10); err != nil {
		securityError(c, err)
		return
	}
	if !checkPassword(a.PasswordHash, req.CurrentPassword) {
		s.auditFailure(c, &model.Audit{Module: "accounts", Action: "change-password", ObjectID: a.ID})
		securityError(c, errPassword)
		return
	}
	if req.Password == req.CurrentPassword {
		securityError(c, errors.New("新密码必须与当前密码不同"))
		return
	}
	hash, err := service.PasswordHash(req.Password)
	if err != nil {
		securityError(c, err)
		return
	}
	entry := &model.Audit{Module: "accounts", Action: "change-password", ObjectID: a.ID}
	err = s.write(c, entry, func(tx *gorm.DB, fresh model.Account) error {
		if fresh.PasswordHash != a.PasswordHash {
			return errSession
		}
		if err := tx.Model(&fresh).Updates(map[string]any{"password_hash": hash, "must_change_password": false}).Error; err != nil {
			return err
		}
		return service.RevokeSessions(tx, fresh.ID)
	})
	if err == nil {
		s.cookie(c, "", -1)
	}
	mutationResult(c, err)
}

type accountRow struct {
	model.Account
	RealName         string `json:"realName"`
	IdentityNumber   string `json:"identityNumber"`
	IdentityInactive bool   `json:"identityInactive"`
	Status           string `json:"status"`
}

func accountQuery(tx *gorm.DB) *gorm.DB {
	return tx.Table("admins").
		Joins("LEFT JOIN members m ON admins.identity_type = 'MEMBER' AND m.id = admins.identity_id").
		Joins("LEFT JOIN teachers t ON admins.identity_type = 'TEACHER' AND t.id = admins.identity_id")
}

func (s *Server) listAccounts(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	page = min(100000, max(1, page))
	q := accountQuery(s.Service.DB)
	for key, column := range map[string]string{"username": "admins.username", "name": "COALESCE(m.name, t.name, '')"} {
		if v := strings.TrimSpace(c.Query(key)); v != "" {
			q = q.Where(column+" LIKE ?", "%"+v+"%")
		}
	}
	for key, column := range map[string]string{"identityType": "admins.identity_type", "role": "admins.role"} {
		if v := c.Query(key); v != "" {
			q = q.Where(column+" = ?", v)
		}
	}
	if status := c.Query("status"); status != "" {
		if status != "ACTIVE" && status != "DISABLED" {
			securityError(c, errFormat)
			return
		}
		q = q.Where("admins.enabled = ?", status == "ACTIVE")
	}
	if c.Query("eligible") == "true" {
		q = q.Where("admins.role IN ? AND admins.enabled = 1 AND admins.must_change_password = 0 AND m.inactive = 0", []string{model.MemberRole, model.Agent})
	}
	var total int64
	var rows = []accountRow{}
	if err := q.Count(&total).Error; err != nil {
		c.Status(500)
		return
	}
	if err := q.Select(`admins.*, COALESCE(m.name,t.name,'') real_name, COALESCE(m.student_no,t.staff_no,'') identity_number,
		 COALESCE(m.inactive,t.inactive,0) identity_inactive, CASE WHEN admins.enabled = 1 THEN 'ACTIVE' ELSE 'DISABLED' END status`).
		Order("admins.id").Limit(20).Offset((page - 1) * 20).Scan(&rows).Error; err != nil {
		c.Status(500)
		return
	}
	c.JSON(200, gin.H{"items": rows, "total": total})
}

func (s *Server) manageAccount(c *gin.Context) {
	action, id := c.Param("action"), idParam(c)
	if id == 0 {
		securityError(c, errFormat)
		return
	}
	entry := &model.Audit{Module: "accounts", Action: action, ObjectID: id}
	var temporaryPassword, hash string
	if action == "reset-password" {
		var err error
		temporaryPassword, err = secret(18)
		if err == nil {
			hash, err = service.PasswordHash(temporaryPassword)
		}
		if err != nil {
			c.Status(500)
			return
		}
	}
	err := s.write(c, entry, func(tx *gorm.DB, _ model.Account) error {
		var a model.Account
		if err := tx.Take(&a, id).Error; err != nil {
			return err
		}
		entry.Before = snapshot(a)
		updates := map[string]any{}
		switch action {
		case "revoke-sessions":
			return service.RevokeSessions(tx, a.ID)
		case "enable":
			if err := service.CheckIdentity(tx, a); err != nil {
				return err
			}
			updates["enabled"] = true
		case "disable":
			if a.Role == model.Admin {
				return service.ErrProtectedAdmin
			}
			updates["enabled"] = false
		case "reset-password":
			updates["password_hash"], updates["must_change_password"] = hash, true
		case "promote":
			if !a.Enabled || a.Role != model.MemberRole || a.IdentityType != model.MemberRole {
				return service.ErrForbidden
			}
			if err := service.CheckIdentity(tx, a); err != nil {
				return err
			}
			updates["role"] = model.Agent
		case "demote":
			if a.Role != model.Agent || a.IdentityID == nil {
				return service.ErrForbidden
			}
			updates["role"] = model.MemberRole
		default:
			return gorm.ErrRecordNotFound
		}
		if err := tx.Model(&a).Updates(updates).Error; err != nil {
			return err
		}
		if err := tx.Take(&a, id).Error; err != nil {
			return err
		}
		entry.After = snapshot(a)
		return service.RevokeSessions(tx, a.ID)
	})
	if err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true, "temporaryPassword": temporaryPassword})
}

func (s *Server) bindAdministrator(c *gin.Context) {
	var req struct {
		MemberID uint
		Password string
	}
	if err := readJSON(c, &req); err != nil || req.MemberID == 0 {
		securityError(c, errFormat)
		return
	}
	if err := s.reserveAttempt(c, "handover", actor(c).Username, 20, 10); err != nil {
		securityError(c, err)
		return
	}
	entry := &model.Audit{Module: "handover", Action: "bind-administrator", ObjectID: req.MemberID}
	err := s.write(c, entry, func(tx *gorm.DB, a model.Account) error {
		if a.IdentityID != nil {
			return errConflict
		}
		if !checkPassword(a.PasswordHash, req.Password) {
			return errPassword
		}
		p, err := service.LookupIdentity(tx, model.MemberRole, req.MemberID)
		if err != nil {
			return err
		}
		if p.Inactive || p.Number == "" {
			return service.ErrInactive
		}
		entry.Before = snapshot(a)
		result := tx.Model(&a).Where("role = ? AND identity_id IS NULL", model.Admin).
			Updates(map[string]any{"identity_type": model.MemberRole, "identity_id": p.ID})
		if result.Error != nil {
			return accountConflict(result.Error)
		}
		if result.RowsAffected != 1 {
			return errConflict
		}
		if err := service.RevokeCode(tx, model.MemberRole, p.ID); err != nil {
			return err
		}
		a.IdentityType, a.IdentityID = model.MemberRole, &p.ID
		entry.After = snapshot(a)
		return service.RevokeSessions(tx, a.ID)
	})
	if err == nil {
		s.cookie(c, "", -1)
	}
	mutationResult(c, err)
}

func (s *Server) handover(c *gin.Context) {
	var req struct {
		AccountID    uint
		Password     string
		PreviousRole string
		Confirm      bool
	}
	if err := readJSON(c, &req); err != nil || req.AccountID == 0 || !req.Confirm || (req.PreviousRole != model.MemberRole && req.PreviousRole != model.Agent) {
		securityError(c, errFormat)
		return
	}
	if err := s.reserveAttempt(c, "handover", actor(c).Username, 20, 10); err != nil {
		securityError(c, err)
		return
	}
	entry := &model.Audit{Module: "handover", Action: "transfer", ObjectID: req.AccountID}
	err := s.write(c, entry, func(tx *gorm.DB, a model.Account) error {
		if a.IdentityID == nil {
			return errors.New("请先绑定负责人本人档案")
		}
		if !checkPassword(a.PasswordHash, req.Password) {
			return errPassword
		}
		var target model.Account
		if err := tx.Take(&target, req.AccountID).Error; err != nil {
			return err
		}
		if !target.Enabled || target.MustChangePassword || target.IdentityType != model.MemberRole ||
			(target.Role != model.MemberRole && target.Role != model.Agent) {
			return errors.New("接收人须为有效且已完成改密的成员账号")
		}
		if err := service.CheckIdentity(tx, target); err != nil {
			return err
		}
		entry.Before = snapshot([]model.Account{a, target})
		result := tx.Model(&a).Where("role = ? AND enabled = 1", model.Admin).Update("role", req.PreviousRole)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errConflict
		}
		result = tx.Model(&target).Where("role = ? AND enabled = 1 AND must_change_password = 0", target.Role).Update("role", model.Admin)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errConflict
		}
		var admins int64
		if err := tx.Model(&model.Account{}).Where("role = ? AND enabled = 1", model.Admin).Count(&admins).Error; err != nil {
			return err
		}
		if admins != 1 {
			return errConflict
		}
		entry.After = snapshot([]model.Account{a, target})
		return service.RevokeSessions(tx, a.ID, target.ID)
	})
	if err == nil {
		s.cookie(c, "", -1)
	}
	mutationResult(c, err)
}

func accountConflict(err error) error {
	var sqliteError interface{ Code() int }
	if errors.As(err, &sqliteError) && (sqliteError.Code() == 2067 || sqliteError.Code() == 1555) {
		return errConflict
	}
	return err
}
