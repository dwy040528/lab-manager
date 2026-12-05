package handler

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

var (
	errDictionaryDuplicate  = errors.New("同一字典内的字典值和显示名称须各自唯一")
	errDictionaryReferenced = errors.New("字典项已被业务引用，请先处理关联数据")
)

type dictionaryChoice struct {
	service.DictionaryOption
	Enabled bool `json:"enabled"`
}

func (s *Server) dictionary(c *gin.Context) {
	db := s.Service.DB
	result := map[string][]dictionaryChoice{}
	err := db.Transaction(func(tx *gorm.DB) error {
		var types []model.DictionaryType
		if err := tx.Find(&types).Error; err != nil {
			return err
		}
		for _, typ := range types {
			result[typ.Code] = []dictionaryChoice{}
		}
		items, err := service.DictionaryItems(tx, "")
		if err != nil {
			return err
		}
		for _, item := range items {
			result[item.TypeCode] = append(result[item.TypeCode], dictionaryChoice{
				DictionaryOption: service.DictionaryOption{Value: item.Value, Label: item.Label, Order: item.SortOrder},
				Enabled:          item.Enabled,
			})
		}
		return nil
	})
	if err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, result)
}

func (s *Server) dictionaryTypes(c *gin.Context) {
	var types []model.DictionaryType
	if err := s.Service.DB.Order("system").Order("code").Find(&types).Error; err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, types)
}

func (s *Server) dictionaryItems(c *gin.Context) {
	type managedItem struct {
		model.DictionaryItem
		References int64 `json:"references"`
	}
	items := []managedItem{}
	code := c.Param("key")
	var request service.DictionaryItemQuery
	if err := bindListQuery(c, &request); err != nil {
		securityError(c, err)
		return
	}
	var total int64
	err := s.Service.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Take(&model.DictionaryType{}, "code = ?", code).Error; err != nil {
			return err
		}
		records := []model.DictionaryItem{}
		q := request.Filter(tx.Model(&model.DictionaryItem{}).Where("dictionary_items.type_code = ?", code))
		q, err := request.SortBy(q, map[string]string{"order": "sort_order", "id": "id", "label": "label"}, "id", "sort_order ASC", "id ASC")
		if err != nil {
			return err
		}
		if err := q.Count(&total).Error; err != nil {
			return err
		}
		if err := request.Slice(q).Find(&records).Error; err != nil {
			return err
		}
		if len(records) == 0 {
			return nil
		}
		values := make([]string, len(records))
		for i, record := range records {
			values[i] = record.Value
		}
		counts, err := service.DictionaryReferenceCounts(tx, code, values...)
		if err != nil {
			return err
		}
		for _, record := range records {
			items = append(items, managedItem{record, counts[record.Value]})
		}
		return nil
	})
	if err != nil {
		securityError(c, err)
		return
	}
	listResponse(c, items, total, request.PageQuery)
}

type dictionaryItemInput struct {
	service.DictionaryOption
	Note string `json:"note"`
}

func (input *dictionaryItemInput) read(c *gin.Context) error {
	if err := readJSON(c, input); err != nil {
		return err
	}
	input.Label = strings.TrimSpace(input.Label)
	input.Note = strings.TrimSpace(input.Note)
	if !input.Valid() {
		return errors.New("显示名称须为 1 至 40 个字符，排序权重须为 0 至 1000 的整数")
	}
	if utf8.RuneCountInString(input.Note) > 500 {
		return errors.New("备注不得超过 500 个字符")
	}
	return nil
}

func checkDictionaryDuplicate(tx *gorm.DB, item model.DictionaryItem) error {
	var count int64
	err := tx.Model(&model.DictionaryItem{}).Where("type_code = ? AND id <> ? AND (value = ? OR label = ?)", item.TypeCode, item.ID, item.Value, item.Label).Count(&count).Error
	if err == nil && count > 0 {
		return errDictionaryDuplicate
	}
	return err
}

func guardDictionaryReference(tx *gorm.DB, item model.DictionaryItem) error {
	referenced, err := service.DictionaryValueReferenced(tx, item.TypeCode, item.Value)
	if err == nil && referenced {
		return errDictionaryReferenced
	}
	return err
}

func (s *Server) saveDictionaryItem(c *gin.Context) {
	action := "create-item"
	if c.Request.Method == "PUT" {
		action = "update-item"
	}
	s.writeDictionaryItem(c, action, func(tx *gorm.DB, typ model.DictionaryType, item *model.DictionaryItem) error {
		var input dictionaryItemInput
		if err := input.read(c); err != nil {
			return err
		}
		if item.ID == 0 && typ.System {
			return errors.New("系统内置枚举由业务代码定义，无法新增")
		}
		if input.Value != item.Value {
			input.Value = strings.TrimSpace(input.Value)
		}
		if item.ID == 0 || input.Value != item.Value {
			if typ.System {
				return errors.New("系统内置枚举的字典值由业务代码固定")
			}
			if !service.ValidNewDictionaryValue(input.Value) {
				return errors.New("字典值须为 1 至 64 个字符，避开分隔符和 Excel 公式前缀")
			}
			if item.ID != 0 {
				if err := guardDictionaryReference(tx, *item); err != nil {
					return err
				}
			}
			item.Value = input.Value
		}
		item.Label, item.SortOrder, item.Note = input.Label, input.Order, input.Note
		if err := checkDictionaryDuplicate(tx, *item); err != nil {
			return err
		}
		return tx.Save(item).Error
	})
}

func (s *Server) setDictionaryItemStatus(c *gin.Context) {
	s.writeDictionaryItem(c, "set-item-status", func(tx *gorm.DB, typ model.DictionaryType, item *model.DictionaryItem) error {
		var input struct{ Enabled *bool }
		if err := readJSON(c, &input); err != nil || input.Enabled == nil {
			return errFormat
		}
		if typ.System {
			return errors.New("系统内置枚举须保持启用")
		}
		if *input.Enabled && !service.ValidNewDictionaryValue(item.Value) {
			return errors.New("请使用可录入 Excel 的字典值启用此项")
		}
		item.Enabled = *input.Enabled
		return tx.Save(item).Error
	})
}

func (s *Server) deleteDictionaryItem(c *gin.Context) {
	s.writeDictionaryItem(c, "delete-item", func(tx *gorm.DB, typ model.DictionaryType, item *model.DictionaryItem) error {
		if typ.System {
			return errors.New("系统内置枚举由业务代码定义，无法删除")
		}
		if err := guardDictionaryReference(tx, *item); err != nil {
			return err
		}
		return tx.Delete(item).Error
	})
}

func (s *Server) writeDictionaryItem(c *gin.Context, action string, operation func(*gorm.DB, model.DictionaryType, *model.DictionaryItem) error) {
	entry := &model.Audit{Module: "dictionary", Action: action, ObjectID: idParam(c)}
	err := s.write(c, entry, func(tx *gorm.DB, _ model.Account) error {
		var typ model.DictionaryType
		if err := tx.Take(&typ, "code = ?", c.Param("key")).Error; err != nil {
			return err
		}
		item := model.DictionaryItem{TypeCode: typ.Code, Enabled: true}
		if action != "create-item" {
			if entry.ObjectID == 0 {
				return errFormat
			}
			if err := tx.Take(&item, "id = ? AND type_code = ?", entry.ObjectID, typ.Code).Error; err != nil {
				return err
			}
			entry.Before = snapshot(item)
		}
		if err := operation(tx, typ, &item); err != nil {
			return err
		}
		entry.ObjectID, entry.Count = item.ID, 1
		if action != "delete-item" {
			entry.After = snapshot(item)
		}
		return nil
	})
	mutationResult(c, err)
}

// updateDictionary preserves the previous bulk endpoint for presentation-only changes.
func (s *Server) updateDictionary(c *gin.Context) {
	code := c.Param("key")
	entry := &model.Audit{Module: "dictionary", Action: "update-" + code}
	err := s.write(c, entry, func(tx *gorm.DB, _ model.Account) error {
		var req struct{ Options []service.DictionaryOption }
		if err := readJSON(c, &req); err != nil {
			return err
		}
		items, err := service.DictionaryItems(tx, code)
		if err != nil {
			return err
		}
		if len(items) == 0 || len(items) != len(req.Options) {
			return errFormat
		}
		options := map[string]service.DictionaryOption{}
		labels := map[string]bool{}
		for _, option := range req.Options {
			option.Label = strings.TrimSpace(option.Label)
			if !option.Valid() || labels[option.Label] {
				return errFormat
			}
			options[option.Value] = option
			labels[option.Label] = true
		}
		entry.Before = snapshot(items)
		for i := range items {
			option, ok := options[items[i].Value]
			if !ok {
				return errFormat
			}
			items[i].Label, items[i].SortOrder = option.Label, option.Order
			if err := tx.Save(&items[i]).Error; err != nil {
				return err
			}
		}
		entry.After, entry.Count = snapshot(items), len(items)
		return nil
	})
	mutationResult(c, err)
}
