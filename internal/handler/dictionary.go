package handler

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
)

const dictionaryPrefix = "dictionary:"

var dictionaryValues = map[string][]string{
	"members.goals":                   {"就业", "考研", "比赛", "其他"},
	"members.role":                    {"负责人", "助理", "正式", "待考核", "自定义"},
	"projects.natures":                {"比赛", "竞赛预备", "工作准备", "练习使用"},
	"projects.progress":               {"开发中", "已完成", "优化中"},
	"competitions.majorMode":          {"待核实", "全专业", "自定义"},
	"competitions.grades":             {"大一", "大二", "大三", "待核实"},
	"competition-records.status":      {"进行中", "已完成"},
	"competition-records.projectMode": {"已有项目", "自定义项目", "无"},
}

type dictionaryOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Order int    `json:"order"`
}

func (s *Server) dictionary(c *gin.Context) {
	result := map[string][]dictionaryOption{}
	for key, values := range dictionaryValues {
		for i, value := range values {
			label := value
			if key == "members.role" && value == "正式" {
				label = "正式成员"
			}
			result[key] = append(result[key], dictionaryOption{Value: value, Label: label, Order: i})
		}
	}
	var overrides []model.Setting
	if err := s.Service.DB.Where("key LIKE ?", dictionaryPrefix+"%").Find(&overrides).Error; err != nil {
		c.Status(500)
		return
	}
	for _, setting := range overrides {
		key := strings.TrimPrefix(setting.Key, dictionaryPrefix)
		var options []dictionaryOption
		if json.Unmarshal([]byte(setting.Value), &options) == nil && validDictionary(key, options) {
			sort.SliceStable(options, func(i, j int) bool { return options[i].Order < options[j].Order })
			result[key] = options
		}
	}
	c.JSON(200, result)
}

func validDictionary(key string, options []dictionaryOption) bool {
	values := dictionaryValues[key]
	if len(values) == 0 || len(values) != len(options) {
		return false
	}
	expected := map[string]bool{}
	for _, value := range values {
		expected[value] = true
	}
	labels := map[string]bool{}
	for _, option := range options {
		if labels[option.Label] {
			return false
		}
		labels[option.Label] = true
		if !expected[option.Value] || option.Label == "" || len([]rune(option.Label)) > 40 || option.Order < 0 || option.Order > 1000 {
			return false
		}
		delete(expected, option.Value)
	}
	return true
}

func (s *Server) updateDictionary(c *gin.Context) {
	key := c.Param("key")
	var req struct{ Options []dictionaryOption }
	if err := readJSON(c, &req); err != nil {
		securityError(c, err)
		return
	}
	for i := range req.Options {
		req.Options[i].Label = strings.TrimSpace(req.Options[i].Label)
	}
	if !validDictionary(key, req.Options) {
		securityError(c, errFormat)
		return
	}
	entry := &model.Audit{Module: "dictionary", Action: "update-" + key}
	err := s.write(c, entry, func(tx *gorm.DB, _ model.Account) error {
		setting := model.Setting{Key: dictionaryPrefix + key}
		if err := tx.Take(&setting, "key = ?", setting.Key).Error; err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		entry.Before = setting.Value
		setting.Value = snapshot(req.Options)
		entry.After = setting.Value
		return tx.Save(&setting).Error
	})
	mutationResult(c, err)
}
