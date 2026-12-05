package handler

import (
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

func (s *Server) getProfile(c *gin.Context) {
	a := actor(c)
	var fields any
	var err error
	if a.IdentityID != nil && a.IdentityType == model.MemberRole {
		var m model.Member
		err = s.Service.DB.Take(&m, *a.IdentityID).Error
		fields = visibleRecord(model.Account{Role: model.MemberRole, IdentityID: a.IdentityID}, m)
	}
	if a.IdentityID != nil && a.IdentityType == model.TeacherRole {
		var t model.Teacher
		err = s.Service.DB.Take(&t, *a.IdentityID).Error
		fields = gin.H{"name": t.Name, "college": t.College, "staffNo": t.StaffNo, "direction": t.Direction, "email": t.Email, "phone": t.Phone}
	}
	if err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, gin.H{"username": a.Username, "role": a.Role, "identityType": a.IdentityType, "fields": fields})
}

func (s *Server) updateProfile(c *gin.Context) {
	a := actor(c)
	if a.IdentityID == nil {
		securityError(c, service.ErrForbidden)
		return
	}
	changes := map[string]any{}
	var goals []string
	switch a.IdentityType {
	case model.MemberRole:
		var req struct {
			Goals             []string
			Direction, Skills string
		}
		if err := readJSON(c, &req); err != nil {
			securityError(c, err)
			return
		}
		if len(req.Direction) > 1200 || len(req.Skills) > 6000 {
			securityError(c, errFormat)
			return
		}
		goals = req.Goals
		changes["goals"], changes["direction"], changes["skills"] = snapshot(req.Goals), strings.TrimSpace(req.Direction), strings.TrimSpace(req.Skills)
	case model.TeacherRole:
		var req struct{ Direction, Email, Phone string }
		if err := readJSON(c, &req); err != nil {
			securityError(c, err)
			return
		}
		email, phone := strings.TrimSpace(req.Email), strings.TrimSpace(req.Phone)
		if len(req.Direction) > 1200 || len(email) > 254 || len(phone) > 64 {
			securityError(c, errFormat)
			return
		}
		if email != "" {
			parsed, err := mail.ParseAddress(email)
			if err != nil || parsed.Address != email {
				securityError(c, errors.New("请输入有效邮箱"))
				return
			}
		}
		changes["direction"], changes["email"], changes["phone"] = strings.TrimSpace(req.Direction), email, phone
	default:
		securityError(c, service.ErrForbidden)
		return
	}
	entry := &model.Audit{Module: "profile", Action: "update", ObjectID: *a.IdentityID}
	err := s.write(c, entry, func(tx *gorm.DB, current model.Account) error {
		if current.IdentityID == nil || *current.IdentityID != *a.IdentityID || current.IdentityType != a.IdentityType {
			return errSession
		}
		if current.IdentityType == model.MemberRole {
			if err := service.ValidateDictionaryChoices(tx, service.MemberGoals, *current.IdentityID, goals); err != nil {
				return err
			}
		}
		table, _ := service.IdentityTable(current.IdentityType)
		changes["updated_at"] = time.Now().UTC()
		return tx.Table(table).Where("id = ? AND inactive = 0", *current.IdentityID).Updates(changes).Error
	})
	mutationResult(c, err)
}
