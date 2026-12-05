package service

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"lab-manager/internal/model"
)

const (
	MemberGoals          = "members.goals"
	MemberDuty           = "members.role"
	ProjectNatures       = "projects.natures"
	ProjectProgress      = "projects.progress"
	CompetitionMajorMode = "competitions.majorMode"
	CompetitionGrades    = "competitions.grades"
	RecordStatus         = "competition-records.status"
	RecordProjectMode    = "competition-records.projectMode"
)

type dictionaryDefinition struct {
	model.DictionaryType
	values        []string
	table, column string
}

var dictionaryDefinitions = []dictionaryDefinition{
	{model.DictionaryType{Code: MemberGoals, Name: "成员发展目标", Description: "用于成员档案和个人资料。"}, []string{"就业", "考研", "比赛", "其他"}, "members", "goals"},
	{model.DictionaryType{Code: MemberDuty, Name: "成员职责", System: true, Description: "用于成员分类、排序和自定义职责。"}, []string{"负责人", "助理", "正式", "待考核", "自定义"}, "", ""},
	{model.DictionaryType{Code: ProjectNatures, Name: "项目性质", Description: "用于项目档案的性质分类。"}, []string{"比赛", "竞赛预备", "工作准备", "练习使用"}, "projects", "natures"},
	{model.DictionaryType{Code: ProjectProgress, Name: "项目进度", System: true, Description: "用于工作台的项目进度统计。"}, []string{"开发中", "已完成", "优化中"}, "", ""},
	{model.DictionaryType{Code: CompetitionMajorMode, Name: "竞赛适配专业方向", System: true, Description: "与建议年级联动，控制自定义专业的录入。"}, []string{"待核实", "全专业", "自定义"}, "", ""},
	{model.DictionaryType{Code: CompetitionGrades, Name: "竞赛建议年级", System: true, Description: "与适配专业方向联动，待核实为互斥选项。"}, []string{"大一", "大二", "大三", "待核实"}, "", ""},
	{model.DictionaryType{Code: RecordStatus, Name: "参赛记录状态", System: true, Description: "控制比赛成绩校验和工作台统计。"}, []string{"进行中", "已完成"}, "", ""},
	{model.DictionaryType{Code: RecordProjectMode, Name: "参赛关联项目方式", System: true, Description: "控制参赛记录如何关联项目。"}, []string{"已有项目", "自定义项目", "无"}, "", ""},
}

func dictionaryDefinitionFor(code string) dictionaryDefinition {
	for _, definition := range dictionaryDefinitions {
		if definition.Code == code {
			return definition
		}
	}
	return dictionaryDefinition{}
}

func allowedEnum(code string, values ...string) bool {
	return allowed(values, dictionaryDefinitionFor(code).values...)
}

type DictionaryOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Order int    `json:"order"`
}

func (option DictionaryOption) Valid() bool {
	return option.Label != "" && utf8.RuneCountInString(option.Label) <= 40 && option.Order >= 0 && option.Order <= 1000
}

func MigrateDictionaries(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&model.DictionaryType{}, &model.DictionaryItem{}); err != nil {
			return err
		}
		return SeedDictionaries(tx)
	})
}

// SeedDictionaries imports legacy settings once per type, including when restoring a v1 backup.
func SeedDictionaries(tx *gorm.DB) error {
	for _, definition := range dictionaryDefinitions {
		typ := definition.DictionaryType
		result := tx.Where("code = ?", typ.Code).FirstOrCreate(&typ)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			continue
		}
		items := make([]model.DictionaryItem, 0, len(definition.values))
		for order, value := range definition.values {
			label := value
			if definition.Code == MemberDuty && value == "正式" {
				label = "正式成员"
			}
			items = append(items, model.DictionaryItem{TypeCode: typ.Code, Value: value, Label: label, SortOrder: order, Enabled: true})
		}
		var setting model.Setting
		legacy := tx.Where("key = ?", "dictionary:"+typ.Code).Limit(1).Find(&setting)
		if legacy.Error != nil {
			return legacy.Error
		}
		var overrides []DictionaryOption
		if legacy.RowsAffected != 0 && json.Unmarshal([]byte(setting.Value), &overrides) == nil && validLegacyOptions(definition.values, overrides) {
			for i, option := range overrides {
				items[i].Value, items[i].Label, items[i].SortOrder = option.Value, option.Label, option.Order
			}
		}
		if !typ.System {
			counts, err := DictionaryReferenceCounts(tx, typ.Code)
			if err != nil {
				return err
			}
			labels := map[string]bool{}
			for _, item := range items {
				delete(counts, item.Value)
				labels[item.Label] = true
			}
			for _, value := range slices.Sorted(maps.Keys(counts)) {
				label := strings.TrimSpace(value)
				if label == "" || utf8.RuneCountInString(label) > 40 || labels[label] {
					for sequence := len(items) + 1; ; sequence++ {
						label = fmt.Sprintf("历史选项 %d", sequence)
						if !labels[label] {
							break
						}
					}
				}
				labels[label] = true
				items = append(items, model.DictionaryItem{TypeCode: typ.Code, Value: value, Label: label, SortOrder: 1000, Note: "从历史业务数据迁移"})
			}
		}
		if err := tx.CreateInBatches(&items, 100).Error; err != nil {
			return err
		}
	}
	return nil
}

// CheckRestoredDictionaries ensures a backup cannot replace code-owned enums or orphan business values.
func CheckRestoredDictionaries(tx *gorm.DB) error {
	for _, definition := range dictionaryDefinitions {
		var typ model.DictionaryType
		if err := tx.Take(&typ, "code = ?", definition.Code).Error; err != nil {
			return err
		}
		if typ != definition.DictionaryType {
			return fmt.Errorf("备份中的字典类型定义不兼容（%s）", definition.Code)
		}
		items, err := DictionaryItems(tx, definition.Code)
		if err != nil {
			return err
		}
		counts, err := DictionaryReferenceCounts(tx, definition.Code)
		if err != nil {
			return err
		}
		labels := map[string]bool{}
		if typ.System && len(items) != len(definition.values) {
			return fmt.Errorf("备份中的系统枚举项不完整（%s）", definition.Code)
		}
		for _, item := range items {
			option := DictionaryOption{item.Value, item.Label, item.SortOrder}
			if !option.Valid() || labels[item.Label] || typ.System && (!item.Enabled || !allowedEnum(typ.Code, item.Value)) {
				return fmt.Errorf("备份中的字典项配置无效（%s）", typ.Code)
			}
			labels[item.Label] = true
			delete(counts, item.Value)
		}
		if len(counts) != 0 {
			return fmt.Errorf("备份中缺少业务数据引用的字典项（%s）", typ.Code)
		}
	}
	return nil
}

func validLegacyOptions(values []string, options []DictionaryOption) bool {
	if len(values) != len(options) {
		return false
	}
	seenValues, seenLabels := map[string]bool{}, map[string]bool{}
	for _, option := range options {
		if !contains(values, option.Value) || !option.Valid() || seenValues[option.Value] || seenLabels[option.Label] {
			return false
		}
		seenValues[option.Value], seenLabels[option.Label] = true, true
	}
	return true
}

func dictionaryReferences(definition dictionaryDefinition) string {
	// Only registered table and column names reach this query.
	return fmt.Sprintf(" FROM %s AS business, json_each(CASE WHEN json_valid(business.%s) THEN business.%s ELSE '[]' END) AS choice WHERE choice.type = 'text'", definition.table, definition.column, definition.column)
}

func DictionaryReferenceCounts(db *gorm.DB, code string, values ...string) (map[string]int64, error) {
	counts := map[string]int64{}
	definition := dictionaryDefinitionFor(code)
	if definition.table == "" {
		return counts, nil
	}
	var rows []struct {
		Value string
		Count int64
	}
	query := "SELECT choice.value AS value, COUNT(DISTINCT business.id) AS count" + dictionaryReferences(definition)
	var args []any
	if len(values) > 0 {
		query += " AND choice.value IN ?"
		args = append(args, values)
	}
	err := db.Raw(query+" GROUP BY choice.value", args...).Scan(&rows).Error
	for _, row := range rows {
		counts[row.Value] = row.Count
	}
	return counts, err
}

func DictionaryValueReferenced(db *gorm.DB, code, value string) (bool, error) {
	definition := dictionaryDefinitionFor(code)
	if definition.table == "" {
		return false, nil
	}
	var referenced bool
	err := db.Raw("SELECT EXISTS (SELECT 1"+dictionaryReferences(definition)+" AND choice.value = ?)", value).Scan(&referenced).Error
	return referenced, err
}

func FilterDynamicDictionary(db *gorm.DB, code, keyword string) (*gorm.DB, bool) {
	definition := dictionaryDefinitionFor(code)
	if definition.table == "" {
		return db, false
	}
	matches := "(SELECT value FROM dictionary_items WHERE type_code = ? AND (value = ? OR label = ?))"
	expression := fmt.Sprintf(`EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(%[1]s) THEN %[1]s ELSE '[]' END) AS choice
		WHERE choice.type = 'text' AND (choice.value IN %[2]s OR (NOT EXISTS %[2]s AND choice.value LIKE ?)))`, definition.table+"."+definition.column, matches)
	return db.Where(expression, code, keyword, keyword, code, keyword, keyword, "%"+keyword+"%"), true
}

func DictionaryItems(db *gorm.DB, code string) ([]model.DictionaryItem, error) {
	items := []model.DictionaryItem{}
	query := db.Order("sort_order").Order("id")
	if code != "" {
		query = query.Where("type_code = ?", code)
	}
	err := query.Find(&items).Error
	return items, err
}

func ValidateDictionaryChoices(db *gorm.DB, code string, id uint, values []string) error {
	if len(values) == 0 {
		return nil
	}
	definition := dictionaryDefinitionFor(code)
	var active []string
	if err := db.Model(&model.DictionaryItem{}).Where("type_code = ? AND enabled = ?", code, true).Pluck("value", &active).Error; err != nil {
		return err
	}
	if allowed(values, active...) {
		return nil
	}
	if id != 0 {
		var previous []string
		if err := db.Raw("SELECT choice.value"+dictionaryReferences(definition)+" AND business.id = ?", id).Scan(&previous).Error; err != nil {
			return err
		}
		if allowed(values, append(active, previous...)...) {
			return nil
		}
	}
	return fmt.Errorf("%s包含未知或已停用的字典值", definition.Name)
}

func ValidNewDictionaryValue(value string) bool {
	first, _ := utf8.DecodeRuneInString(value)
	return value != "" && value == strings.TrimSpace(value) && utf8.RuneCountInString(value) <= 64 && strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) || strings.ContainsRune(",，、;；", r)
	}) == -1 && !strings.ContainsRune("=+-@", first)
}
