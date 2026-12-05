package handler

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"strconv"
	"strings"
)

func (s *Server) listAudit(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	page = min(1000000, max(1, page))
	var entries []model.Audit
	var total int64
	db := s.Service.DB.Model(&model.Audit{})
	if err := db.Count(&total).Error; err != nil {
		c.Status(500)
		return
	}
	if err := db.Order("id DESC").Limit(20).Offset((page - 1) * 20).Find(&entries).Error; err != nil {
		c.Status(500)
		return
	}
	c.JSON(200, gin.H{"items": entries, "total": total})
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
