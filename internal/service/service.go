package service

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"reflect"
	"strings"
	"time"
)

type Service struct{ DB *gorm.DB }

func NewEntity(kind string) any {
	switch kind {
	case "teachers":
		return &model.Teacher{}
	case "members":
		return &model.Member{}
	case "assets":
		return &model.Asset{}
	case "projects":
		return &model.Project{}
	case "competitions":
		return &model.Competition{}
	case "competition-records":
		return &model.CompetitionRecord{}
	case "development-plans":
		return &model.DevelopmentPlan{}
	}
	return nil
}
func NewSlice(kind string) any {
	switch kind {
	case "teachers":
		return &[]model.Teacher{}
	case "members":
		return &[]model.Member{}
	case "assets":
		return &[]model.Asset{}
	case "projects":
		return &[]model.Project{}
	case "competitions":
		return &[]model.Competition{}
	case "competition-records":
		return &[]model.CompetitionRecord{}
	case "development-plans":
		return &[]model.DevelopmentPlan{}
	}
	return nil
}
func Preload(q *gorm.DB, kind string) *gorm.DB {
	switch kind {
	case "projects":
		return q.Preload("Teachers").Preload("Leader").Preload("Members").Preload("Competitions")
	case "competition-records":
		return q.Preload("Teachers").Preload("Competition").Preload("Members").Preload("Project")
	case "development-plans":
		return q.Preload("Member").Preload("Projects").Preload("Competitions")
	}
	return q
}
func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}
func allowed(a []string, choices ...string) bool {
	for _, x := range a {
		if !contains(choices, x) {
			return false
		}
	}
	return true
}
func required(s string) bool { return strings.TrimSpace(s) != "" }
func exists(db *gorm.DB, entity any, id uint) bool {
	if id == 0 {
		return false
	}
	var n int64
	db.Model(entity).Where("id = ?", id).Count(&n)
	return n == 1
}
func checkMembers(db *gorm.DB, xs []model.Member) bool {
	seen := map[uint]bool{}
	for _, x := range xs {
		if seen[x.ID] || !exists(db, &model.Member{}, x.ID) {
			return false
		}
		seen[x.ID] = true
	}
	return true
}
func checkProjects(db *gorm.DB, xs []model.Project) bool {
	seen := map[uint]bool{}
	for _, x := range xs {
		if seen[x.ID] || !exists(db, &model.Project{}, x.ID) {
			return false
		}
		seen[x.ID] = true
	}
	return true
}
func checkCompetitions(db *gorm.DB, xs []model.Competition) bool {
	seen := map[uint]bool{}
	for _, x := range xs {
		if seen[x.ID] || !exists(db, &model.Competition{}, x.ID) {
			return false
		}
		seen[x.ID] = true
	}
	return true
}
func checkTeachers(db *gorm.DB, teachers []model.TeacherReference) error {
	seen := map[uint]bool{}
	for i, teacher := range teachers {
		if seen[teacher.ID] || !exists(db, &model.Teacher{}, teacher.ID) {
			return errors.New("指导老师不存在或重复")
		}
		seen[teacher.ID] = true
		teachers[i] = model.TeacherReference{ID: teacher.ID}
	}
	return nil
}
func Validate(db *gorm.DB, entity any) error {
	return validate(db, entity, 0)
}

func validate(db *gorm.DB, entity any, id uint) error {
	bad := func(s string) error { return errors.New(s) }
	switch x := entity.(type) {
	case *model.Member:
		x.StudentNo = strings.TrimSpace(x.StudentNo)
		x.Name = strings.TrimSpace(x.Name)
		x.Major = strings.TrimSpace(x.Major)
		if !required(x.StudentNo) || !required(x.Name) || !required(x.Major) {
			return bad("学号、姓名和专业必填")
		}
		if len(x.StudentNo) > 128 || len(x.Name) > 256 {
			return bad("学号不得超过 128 字节，姓名不得超过 256 字节")
		}
		if err := ValidateDictionaryChoices(db, MemberGoals, id, x.Goals); err != nil {
			return err
		}
		if !allowedEnum(MemberDuty, x.Role) {
			return bad("职责无效")
		}
		if x.Role == "自定义" && !required(x.CustomRole) {
			return bad("请填写自定义职责")
		}
	case *model.Teacher:
		x.Name = strings.TrimSpace(x.Name)
		x.College = strings.TrimSpace(x.College)
		if x.StaffNo != nil {
			number := strings.TrimSpace(*x.StaffNo)
			if number == "" || len(number) > 128 {
				return bad("工号必须为 1 至 128 字节")
			}
			x.StaffNo = &number
		}
		if x.Name == "" || len(x.Name) > 256 {
			return bad("姓名必填且不得超过 256 字节")
		}
	case *model.Asset:
		if x.Quantity != nil && *x.Quantity < 0 {
			return bad("数量必须为非负整数")
		}
		if !required(x.Name) {
			return bad("资产名称必填")
		}
		if x.StockDate != "" {
			if _, err := time.Parse("2006-01-02", x.StockDate); err != nil {
				return bad("入库日期格式应为 YYYY-MM-DD")
			}
		}
	case *model.Competition:
		x.Name = strings.TrimSpace(x.Name)
		x.Track = strings.TrimSpace(x.Track)
		if !required(x.Name) {
			return bad("竞赛名称必填")
		}
		if !allowedEnum(CompetitionMajorMode, x.MajorMode) {
			return bad("专业方向无效")
		}
		if x.MajorMode == "自定义" && len(x.Majors) == 0 {
			return bad("请填写自定义专业方向")
		}
		if !allowedEnum(CompetitionGrades, x.Grades...) || contains(x.Grades, "待核实") && len(x.Grades) > 1 {
			return bad("建议年级无效：待核实不能与其他年级同时选择")
		}
		if (x.MajorMode == "待核实") != contains(x.Grades, "待核实") {
			return bad("适配专业方向和建议年级的待核实必须同时选择")
		}
	case *model.Project:
		if !required(x.Name) || !exists(db, &model.Member{}, x.LeaderID) {
			return bad("项目名称及有效负责人必填")
		}
		if err := ValidateDictionaryChoices(db, ProjectNatures, id, x.Natures); err != nil {
			return err
		}
		if !allowedEnum(ProjectProgress, x.Progress) {
			return bad("项目进度无效")
		}
		for _, member := range x.Members {
			if member.ID == x.LeaderID {
				return bad("项目负责人不能同时作为项目成员")
			}
		}
		if err := checkTeachers(db, x.Teachers); err != nil {
			return err
		}
		if !checkMembers(db, x.Members) || !checkCompetitions(db, x.Competitions) {
			return bad("项目成员或竞赛不存在，或包含重复项")
		}
	case *model.CompetitionRecord:
		if err := checkTeachers(db, x.Teachers); err != nil {
			return err
		}
		if x.Year < 1900 || x.Year > 9999 {
			return bad("年份无效")
		}
		if (x.CompetitionID == nil) == !required(x.CustomCompetition) {
			return bad("请选择竞赛或填写自定义比赛名称")
		}
		if x.CompetitionID != nil && !exists(db, &model.Competition{}, *x.CompetitionID) {
			return bad("竞赛不存在")
		}
		if !allowedEnum(RecordStatus, x.Status) || x.Status == "已完成" && !required(x.Result) {
			return bad("状态无效或已完成比赛缺少结果")
		}
		if !checkMembers(db, x.Members) {
			return bad("成员不存在或重复")
		}
		switch x.ProjectMode {
		case "已有项目":
			if x.ProjectID == nil || !exists(db, &model.Project{}, *x.ProjectID) || required(x.CustomProject) {
				return bad("请选择有效项目")
			}
		case "自定义项目":
			if x.ProjectID != nil || !required(x.CustomProject) {
				return bad("请填写自定义项目")
			}
		case "无":
			if x.ProjectID != nil || required(x.CustomProject) {
				return bad("无项目时不可填写项目")
			}
		default:
			return bad("关联项目方式无效")
		}
	case *model.DevelopmentPlan:
		if !exists(db, &model.Member{}, x.MemberID) || !checkProjects(db, x.Projects) || !checkCompetitions(db, x.Competitions) {
			return bad("成员、项目或竞赛不存在，或关联重复")
		}
	default:
		return bad("未知模块")
	}
	return nil
}
func (s Service) Save(db *gorm.DB, entity any, id uint) error {
	if id == 0 {
		if f := reflect.ValueOf(entity).Elem().FieldByName("ID"); f.IsValid() && f.CanSet() {
			f.SetUint(0)
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := validate(tx, entity, id); err != nil {
			return err
		}
		if asset, ok := entity.(*model.Asset); ok && asset.Quantity == nil {
			quantity := 1
			if id != 0 {
				var existing model.Asset
				if err := tx.Select("quantity").First(&existing, id).Error; err != nil {
					return errors.New("记录不存在")
				}
				if existing.Quantity != nil {
					quantity = *existing.Quantity
				}
			}
			asset.Quantity = &quantity
		}
		if id == 0 {
			if err := tx.Omit("Teachers.*").Create(entity).Error; err != nil {
				return fmt.Errorf("保存失败：记录重复或关联无效")
			}
			return nil
		}
		var count int64
		if err := tx.Model(entity).Where("id = ?", id).Count(&count).Error; err != nil || count == 0 {
			return errors.New("记录不存在")
		}
		if err := tx.Model(entity).Where("id = ?", id).Omit("id", "created_at").Select("*").Omit("Leader", "Member", "Competition", "Project", "Members", "Competitions", "Projects", "Teachers", "LegacyTeachers").Updates(entity).Error; err != nil {
			return errors.New("保存失败：记录重复或关联无效")
		}
		switch x := entity.(type) {
		case *model.Project:
			x.ID = id
			if x.Teachers != nil {
				if err := tx.Model(x).Omit("Teachers.*").Association("Teachers").Replace(x.Teachers); err != nil {
					return errors.New("保存指导老师失败")
				}
			}
			if err := tx.Model(x).Association("Members").Replace(x.Members); err != nil {
				return errors.New("保存关联失败")
			}
			if err := tx.Model(x).Association("Competitions").Replace(x.Competitions); err != nil {
				return errors.New("保存关联失败")
			}
			return nil
		case *model.CompetitionRecord:
			x.ID = id
			if x.Teachers != nil {
				if err := tx.Model(x).Omit("Teachers.*").Association("Teachers").Replace(x.Teachers); err != nil {
					return errors.New("保存指导老师失败")
				}
			}
			if err := tx.Model(x).Association("Members").Replace(x.Members); err != nil {
				return errors.New("保存关联失败")
			}
			return nil
		case *model.DevelopmentPlan:
			x.ID = id
			if err := tx.Model(x).Association("Projects").Replace(x.Projects); err != nil {
				return errors.New("保存关联失败")
			}
			if err := tx.Model(x).Association("Competitions").Replace(x.Competitions); err != nil {
				return errors.New("保存关联失败")
			}
			return nil
		}
		return nil
	})
}
func (s Service) Delete(kind string, id uint) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		checks := map[string][]string{"teachers": {"SELECT count(*) FROM project_teachers WHERE teacher_id = ?", "SELECT count(*) FROM competition_record_teachers WHERE teacher_id = ?"}, "members": {"SELECT count(*) FROM projects WHERE leader_id = ?", "SELECT count(*) FROM project_members WHERE member_id = ?", "SELECT count(*) FROM competition_record_members WHERE member_id = ?", "SELECT count(*) FROM development_plans WHERE member_id = ?"}, "projects": {"SELECT count(*) FROM competition_records WHERE project_id = ?", "SELECT count(*) FROM development_plan_projects WHERE project_id = ?"}, "competitions": {"SELECT count(*) FROM competition_records WHERE competition_id = ?", "SELECT count(*) FROM project_competitions WHERE competition_id = ?", "SELECT count(*) FROM development_plan_competitions WHERE competition_id = ?"}}
		for _, q := range checks[kind] {
			var n int64
			if err := tx.Raw(q, id).Scan(&n).Error; err != nil {
				return errors.New("删除失败，请重试")
			}
			if n > 0 {
				return errors.New("该记录已被其他业务引用，请先处理关联关系")
			}
		}
		e := NewEntity(kind)
		if e == nil {
			return errors.New("未知模块")
		}
		for _, table := range map[string][]string{"projects": {"project_members", "project_competitions", "project_teachers"}, "development-plans": {"development_plan_projects", "development_plan_competitions"}, "competition-records": {"competition_record_members", "competition_record_teachers"}}[kind] {
			col := map[string]string{"projects": "project_id", "development-plans": "development_plan_id", "competition-records": "competition_record_id"}[kind]
			if err := tx.Exec("DELETE FROM "+table+" WHERE "+col+" = ?", id).Error; err != nil {
				return errors.New("删除失败，请重试")
			}
		}
		result := tx.Delete(e, id)
		if result.Error != nil {
			return errors.New("删除失败，请检查关联关系")
		}
		if result.RowsAffected == 0 {
			return errors.New("记录不存在")
		}
		return nil
	})
}
