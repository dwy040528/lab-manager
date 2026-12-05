package service

import (
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Teacher{}, &model.Member{}, &model.Asset{}, &model.Competition{}, &model.Project{}, &model.CompetitionRecord{}, &model.DevelopmentPlan{}); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Setting{}); err != nil {
		t.Fatal(err)
	}
	if err = MigrateDictionaries(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func TestRelationsAndDelete(t *testing.T) {
	db := testDB(t)
	s := Service{DB: db}
	m := model.Member{StudentNo: "001", Name: "张三", Major: "计算机", Role: "正式"}
	if err := s.Save(db, &m, 0); err != nil {
		t.Fatal(err)
	}
	c := model.Competition{Name: "比赛", Track: "软件", MajorMode: "全专业"}
	if err := s.Save(db, &c, 0); err != nil {
		t.Fatal(err)
	}
	p := model.Project{Name: "项目", LeaderID: m.ID, Progress: "开发中", Members: []model.Member{{Base: model.Base{ID: m.ID}}}, Competitions: []model.Competition{{Base: model.Base{ID: c.ID}}}}
	if err := s.Save(db, &p, 0); err == nil {
		t.Fatal("负责人和成员应互斥")
	}
	teammate := model.Member{StudentNo: "002", Name: "李四", Major: "计算机", Role: "正式"}
	if err := s.Save(db, &teammate, 0); err != nil {
		t.Fatal(err)
	}
	p.Members[0].ID = teammate.ID
	if err := s.Save(db, &p, 0); err != nil {
		t.Fatal(err)
	}
	var got model.Project
	if err := Preload(db, "projects").First(&got, p.ID).Error; err != nil || len(got.Members) != 1 || len(got.Competitions) != 1 {
		t.Fatalf("关系未保存: %+v %v", got, err)
	}
	if err := s.Delete("members", m.ID); err == nil {
		t.Fatal("被引用成员不应删除")
	}
	if err := s.Delete("competitions", c.ID); err == nil {
		t.Fatal("被引用竞赛不应删除")
	}
	p.Members = nil
	p.Competitions = nil
	if err := s.Save(db, &p, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("competitions", c.ID); err != nil {
		t.Fatal(err)
	}
}
func TestValidation(t *testing.T) {
	db := testDB(t)
	c := model.Competition{Name: "比赛", MajorMode: "全专业", Grades: []string{"大一", "待核实"}}
	if Validate(db, &c) == nil {
		t.Fatal("待核实应与其他年级互斥")
	}
	r := model.CompetitionRecord{Year: 2025, CustomCompetition: "比赛", Status: "已完成", ProjectMode: "无"}
	if Validate(db, &r) == nil {
		t.Fatal("已完成比赛必须填写结果")
	}
	r.Result = "获奖"
	if err := Validate(db, &r); err != nil {
		t.Fatal(err)
	}
}

func TestCompetitionUnverifiedFields(t *testing.T) {
	db := testDB(t)
	tests := []struct {
		name   string
		mode   string
		grades []string
		valid  bool
	}{
		{"both unverified", "待核实", []string{"待核实"}, true},
		{"concrete choices", "全专业", []string{"大一", "大二"}, true},
		{"unverified major with grade", "待核实", []string{"大一"}, false},
		{"unverified grade with major", "全专业", []string{"待核实"}, false},
		{"unverified major without grade", "待核实", nil, false},
		{"unverified mixed with grade", "待核实", []string{"待核实", "大一"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			competition := model.Competition{Name: "比赛", MajorMode: tt.mode, Grades: tt.grades}
			if err := Validate(db, &competition); (err == nil) != tt.valid {
				t.Fatalf("Validate() error = %v, want valid %v", err, tt.valid)
			}
		})
	}
}

func TestRecordProjectModes(t *testing.T) {
	db := testDB(t)
	s := Service{DB: db}
	member := model.Member{StudentNo: "1", Name: "成员", Major: "软件", Role: "正式"}
	if err := s.Save(db, &member, 0); err != nil {
		t.Fatal(err)
	}
	project := model.Project{Name: "项目", LeaderID: member.ID, Progress: "开发中"}
	if err := s.Save(db, &project, 0); err != nil {
		t.Fatal(err)
	}
	tests := []model.CompetitionRecord{{Year: 2026, CustomCompetition: "算法赛", Status: "进行中", ProjectMode: "无"}, {Year: 2026, CustomCompetition: "算法赛", Status: "已完成", Result: "未获奖", ProjectMode: "自定义项目", CustomProject: "独立项目"}, {Year: 2026, CustomCompetition: "算法赛", Status: "进行中", ProjectMode: "已有项目", ProjectID: &project.ID}}
	for _, record := range tests {
		if err := s.Save(db, &record, 0); err != nil {
			t.Fatalf("模式 %s: %v", record.ProjectMode, err)
		}
	}
	if err := s.Delete("projects", project.ID); err == nil {
		t.Fatal("引用项目的参赛记录必须阻止删除")
	}
	invalid := tests[0]
	invalid.CustomProject = "不应出现"
	if Validate(db, &invalid) == nil {
		t.Fatal("无项目模式不可包含项目名称")
	}
}

func TestManagementMigration(t *testing.T) {
	db := testDB(t)
	member := model.Member{StudentNo: "001", Name: "张三"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	project := model.Project{Name: "旧项目", LeaderID: member.ID, Members: []model.Member{member}, LegacyTeachers: []string{" 李老师 ", "李老师", "王老师"}}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	asset := model.Asset{Name: "旧资产"}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := MigrateManagementData(db); err != nil {
			t.Fatal(err)
		}
	}
	var got model.Project
	if err := Preload(db, "projects").First(&got, project.ID).Error; err != nil {
		t.Fatal(err)
	}
	if len(got.Teachers) != 2 || len(got.Members) != 0 || got.LeaderID != member.ID || len(got.LegacyTeachers) != 0 {
		t.Fatalf("项目迁移结果: %+v", got)
	}
	var teachers int64
	if err := db.Model(&model.Teacher{}).Count(&teachers).Error; err != nil || teachers != 2 {
		t.Fatalf("老师总数: %d, %v", teachers, err)
	}
	if err := db.First(&asset, asset.ID).Error; err != nil || asset.Quantity == nil || *asset.Quantity != 1 {
		t.Fatalf("资产数量迁移失败: %+v, %v", asset, err)
	}
	service := Service{DB: db}
	if err := service.Delete("teachers", got.Teachers[0].ID); err == nil {
		t.Fatal("仍被引用的老师应禁止删除")
	}
	got.Progress = "开发中"
	got.Teachers = []model.TeacherReference{}
	if err := service.Save(db, &got, got.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete("teachers", 1); err != nil {
		t.Fatal(err)
	}
}
