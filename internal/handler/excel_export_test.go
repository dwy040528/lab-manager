package handler

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
	"lab-manager/internal/model"
)

func readExportBook(t *testing.T, response *httptest.ResponseRecorder) *excelize.File {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("export: %d %s", response.Code, response.Body)
	}
	book, err := excelize.OpenReader(bytes.NewReader(response.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = book.Close() })
	return book
}

func assertSheetRows(t *testing.T, book *excelize.File, sheet string, want [][]string) {
	t.Helper()
	got, err := book.GetRows(sheet)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("sheet %q: got %v, want %v, err=%v", sheet, got, want, err)
	}
}

func TestTeacherMemberExportFieldsAndRelations(t *testing.T) {
	db, router := setup(t)
	people := []model.Member{
		{StudentNo: "001", Name: "勾选成员", Goals: []string{"就业"}, Skills: "私有技能", Notes: "私有备注"},
		{StudentNo: "002", Name: "其他成员"},
	}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	teachers := []model.Teacher{{Name: "指导老师"}, {Name: "其他老师"}}
	if err := db.Create(&teachers).Error; err != nil {
		t.Fatal(err)
	}
	own := model.TeacherReference{ID: teachers[0].ID}
	other := model.TeacherReference{ID: teachers[1].ID}
	projects := []model.Project{
		{Name: "负责项目", LeaderID: people[0].ID, Teachers: []model.TeacherReference{own}, Progress: "开发中"},
		{Name: "参加项目", LeaderID: people[1].ID, Members: []model.Member{people[0]}, Teachers: []model.TeacherReference{own}, Progress: "已完成"},
		{Name: "不可见项目", LeaderID: people[0].ID, Teachers: []model.TeacherReference{other}},
		{Name: "他人项目", LeaderID: people[1].ID, Teachers: []model.TeacherReference{own}},
	}
	if err := db.Omit("Teachers.*", "Members.*").Create(&projects).Error; err != nil {
		t.Fatal(err)
	}
	competition := model.Competition{Name: "校赛", Track: "软件"}
	if err := db.Create(&competition).Error; err != nil {
		t.Fatal(err)
	}
	records := []model.CompetitionRecord{
		{Year: 2026, CompetitionID: &competition.ID, Members: []model.Member{people[0]}, Teachers: []model.TeacherReference{own}, Status: "已完成", Result: "一等奖"},
		{Year: 2025, CustomCompetition: "自定义比赛", Members: []model.Member{people[0]}, Teachers: []model.TeacherReference{own}, Status: "进行中"},
		{Year: 2026, CustomCompetition: "不可见比赛", Members: []model.Member{people[0]}, Teachers: []model.TeacherReference{other}},
		{Year: 2026, CustomCompetition: "他人比赛", Members: []model.Member{people[1]}, Teachers: []model.TeacherReference{own}},
	}
	if err := db.Omit("Teachers.*", "Members.*").Create(&records).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teachers[0].ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	teacher := signIn(t, router, "teacher")
	fields := request(router, "GET", "/api/members/export/fields", nil, teacher, "")
	if fields.Code != 200 || !bytes.Contains(fields.Body.Bytes(), []byte(`"key":"name"`)) || bytes.Contains(fields.Body.Bytes(), []byte(`"key":"skills"`)) {
		t.Fatalf("teacher fields: %d %s", fields.Code, fields.Body)
	}
	hidden := request(router, "POST", "/api/members/export", []byte(`{"fields":["skills"]}`), teacher, "application/json")
	if hidden.Code != 400 {
		t.Fatalf("teacher exported hidden fields: %d", hidden.Code)
	}
	body := []byte(fmt.Sprintf(`{"ids":[%d],"fields":["name"],"projects":true,"competitionRecords":true}`, people[0].ID))
	book := readExportBook(t, request(router, "POST", "/api/members/export", body, teacher, "application/json"))
	assertSheetRows(t, book, book.GetSheetName(0), [][]string{{"姓名"}, {"勾选成员"}})
	if dimension, err := book.GetSheetDimension(book.GetSheetName(0)); err != nil || dimension != "A1:A2" {
		t.Fatalf("member sheet dimension: %q, %v", dimension, err)
	}
	assertSheetRows(t, book, "关联项目", [][]string{
		{"成员名单行号", "姓名", "项目名称", "成员角色", "项目进度"},
		{"2", "勾选成员", "负责项目", "项目负责人", "开发中"},
		{"2", "勾选成员", "参加项目", "项目成员", "已完成"},
	})
	assertSheetRows(t, book, "实际参赛记录", [][]string{
		{"成员名单行号", "姓名", "年份", "比赛名称", "赛道", "状态", "比赛成绩"},
		{"2", "勾选成员", "2026", "校赛", "软件", "已完成", "一等奖"},
		{"2", "勾选成员", "2025", "自定义比赛", "", "进行中"},
	})
	body = []byte(fmt.Sprintf(`{"ids":[%d,%d]}`, projects[0].ID, projects[2].ID))
	outOfScope := request(router, "POST", "/api/projects/export", body, teacher, "application/json")
	if outOfScope.Code != 400 {
		t.Fatalf("selected export accepted an out-of-scope project: %d", outOfScope.Code)
	}
	assets := []model.Asset{{Name: "示波器"}, {Name: "万用表"}}
	if err := db.Create(&assets).Error; err != nil {
		t.Fatal(err)
	}
	body = []byte(fmt.Sprintf(`{"ids":[%d]}`, assets[1].ID))
	book = readExportBook(t, request(router, "POST", "/api/assets/export", body, teacher, "application/json"))
	rows, err := book.GetRows(book.GetSheetName(0))
	if err != nil || len(rows) != 2 || rows[1][1] != "万用表" {
		t.Fatalf("teacher selected asset export: %v %v", rows, err)
	}
}

func TestBatchExportScopes(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	people := []model.Member{{StudentNo: "010", Name: "张三"}, {StudentNo: "020", Name: "李四"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	plans := []model.DevelopmentPlan{{MemberID: people[0].ID}, {MemberID: people[1].ID}}
	if err := db.Create(&plans).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(fmt.Sprintf(`{"memberIds":[%d]}`, people[1].ID))
	planBook := readExportBook(t, request(router, "POST", "/api/development-plans/export", body, admin, "application/json"))
	rows, err := planBook.GetRows(planBook.GetSheetName(0))
	if err != nil || len(rows) != 2 || rows[1][1] != "020" {
		t.Fatalf("selected members' plans: %v %v", rows, err)
	}

	options := []byte(`{"fields":["name"]}`)
	filtered := readExportBook(t, request(router, "POST", "/api/members/export?q=010&field=studentNo", options, admin, "application/json"))
	assertSheetRows(t, filtered, filtered.GetSheetName(0), [][]string{{"姓名"}, {"张三"}})
	body = []byte(fmt.Sprintf(`{"ids":[%d,%d],"fields":["name"]}`, people[1].ID, people[1].ID))
	selected := readExportBook(t, request(router, "POST", "/api/members/export?q=010&field=studentNo", body, admin, "application/json"))
	assertSheetRows(t, selected, selected.GetSheetName(0), [][]string{{"姓名"}, {"李四"}})
	response := request(router, "POST", "/api/members/export", []byte(`{"ids":[]}`), admin, "application/json")
	if response.Code != 400 {
		t.Fatalf("empty selection should not export all records: %d", response.Code)
	}
}
