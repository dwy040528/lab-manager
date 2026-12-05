package handler

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
	"strings"
)

func (s *Server) listAudit(c *gin.Context) {
	var request service.AuditQuery
	if err := bindListQuery(c, &request); err != nil {
		securityError(c, err)
		return
	}
	q, err := request.Filter(s.Service.DB)
	if err == nil {
		q, err = request.SortBy(q, map[string]string{"id": "audits.id", "createdAt": "audits.created_at", "actor": "audits.actor"}, "audits.id", "audits.id DESC")
	}
	if err != nil {
		securityError(c, err)
		return
	}
	entries := []model.Audit{}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		c.Status(500)
		return
	}
	if err := request.Slice(q).Find(&entries).Error; err != nil {
		c.Status(500)
		return
	}
	listResponse(c, entries, total, request.PageQuery)
}

const defaultTitle = "实验室综合管理系统"

func (s *Server) getSettings(c *gin.Context) {
	var setting model.Setting
	err := s.Service.DB.Take(&setting, "key = ?", "title").Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		setting.Value = defaultTitle
	} else if err != nil {
		c.Status(500)
		return
	}
	c.JSON(200, gin.H{"title": setting.Value})
}

func (s *Server) updateSettings(c *gin.Context) {
	entry := &model.Audit{Module: "settings", Action: "update"}
	err := s.write(c, entry, func(tx *gorm.DB, _ model.Account) error {
		var req struct{ Title string }
		if c.ShouldBindJSON(&req) != nil {
			return errors.New("请求格式无效")
		}
		title := strings.TrimSpace(req.Title)
		if title == "" || len([]rune(title)) > 80 {
			return errors.New("显示名称必须为 1 至 80 个字符")
		}
		setting := model.Setting{Key: "title", Value: defaultTitle}
		if err := tx.Take(&setting, "key = ?", setting.Key).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		entry.Before = snapshot(setting.Value)
		setting.Value = title
		entry.After = snapshot(title)
		return tx.Save(&setting).Error
	})
	mutationResult(c, err)
}
