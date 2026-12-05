package handler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

type resultPage struct {
	Items []struct {
		ID uint `json:"id"`
	} `json:"items"`
	Total int `json:"total"`
	Page  int `json:"page"`
	Size  int `json:"pageSize"`
}

func filterPath(path string, entries ...string) string {
	values := url.Values{}
	for i := 0; i < len(entries); i += 2 {
		values.Add(entries[i], entries[i+1])
	}
	return "/api/" + path + "?" + values.Encode()
}

func assertQueryPage(t *testing.T, router http.Handler, cookie *http.Cookie, path string, total int, ids ...uint) {
	t.Helper()
	response := request(router, "GET", path, nil, cookie, "")
	var result resultPage
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 {
		t.Fatalf("%s: %d %s", path, response.Code, response.Body)
	}
	got := make([]uint, len(result.Items))
	for i, row := range result.Items {
		got[i] = row.ID
	}
	if result.Total != total || (len(ids) != 0 && !reflect.DeepEqual(got, ids)) || (total == 0 && len(got) != 0) || result.Page < 1 || result.Size < 1 {
		t.Fatalf("%s: got ids=%v total=%d page=%d size=%d, want ids=%v total=%d", path, got, result.Total, result.Page, result.Size, ids, total)
	}
}

func saveQueryFixtures(t *testing.T, db *gorm.DB, rows any) {
	t.Helper()
	if err := db.Omit("Teachers.*", "Members.*", "Projects.*", "Competitions.*").Create(rows).Error; err != nil {
		t.Fatal(err)
	}
}

func TestBusinessCombinedQueries(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	members := []model.Member{
		{StudentNo: "001", Name: "张一", Major: "计算机", Role: "正式", Goals: []string{"就业", "考研"}, Direction: "Web"},
		{StudentNo: "002", Name: "张二", Major: "计算机", Role: "助理", Goals: []string{"比赛"}, Direction: "芯片"},
		{StudentNo: "003", Name: "周三", Major: "通信", Role: "正式", Goals: []string{"考研"}, Direction: "Web"},
	}
	saveQueryFixtures(t, db, &members)
	teachers := []model.Teacher{{Name: "林老师", College: "工学院", LabTeacher: true}, {Name: "王老师", College: "理学院"}}
	saveQueryFixtures(t, db, &teachers)
	competitions := []model.Competition{
		{Name: "软件竞赛", Track: "应用", Level: "国家级", Focus: true, Grades: []string{"大一", "大二"}},
		{Name: "软件竞赛", Track: "基础", Level: "省级", Focus: true, Grades: []string{"大三"}},
	}
	saveQueryFixtures(t, db, &competitions)
	projects := []model.Project{
		{Name: "同名项目", LeaderID: 1, Members: []model.Member{members[1], members[2]}, Teachers: []model.TeacherReference{{ID: 1}},
			Competitions: []model.Competition{competitions[0], competitions[1]}, Progress: "开发中", Natures: []string{"比赛"}},
		{Name: "同名项目", LeaderID: 1, Members: []model.Member{members[1]}, Teachers: []model.TeacherReference{{ID: 1}},
			Competitions: []model.Competition{competitions[0]}, Progress: "开发中", Natures: []string{"比赛"}},
		{Name: "无关项目", LeaderID: 3, Teachers: []model.TeacherReference{{ID: 2}}, Progress: "已完成"},
	}
	saveQueryFixtures(t, db, &projects)
	records := []model.CompetitionRecord{
		{Year: 2025, CompetitionID: &competitions[0].ID, ProjectID: &projects[0].ID, Status: "已完成", Result: "一等奖",
			Members: []model.Member{members[0], members[1]}, Teachers: []model.TeacherReference{{ID: 1}}},
		{Year: 2025, CompetitionID: &competitions[1].ID, ProjectID: &projects[1].ID, Status: "进行中",
			Members: []model.Member{members[0]}, Teachers: []model.TeacherReference{{ID: 2}}},
		{Year: 2026, CustomCompetition: "独立比赛", Status: "进行中"},
	}
	saveQueryFixtures(t, db, &records)
	assets := []model.Asset{
		{Name: "板卡 A", Model: "Rev_1", Quantity: new(4), StockDate: "2026-12-01"},
		{Name: "板卡 B", Model: "RevA1", Quantity: new(6), StockDate: "2026-12-03"},
		{Name: "板卡 C", Model: "Rev_1", Quantity: new(2), StockDate: "2026-12-02"},
	}
	saveQueryFixtures(t, db, &assets)
	plans := []model.DevelopmentPlan{
		{MemberID: 1, Projects: []model.Project{projects[0]}, Competitions: []model.Competition{competitions[0]}},
		{MemberID: 2, Projects: []model.Project{projects[1]}, Competitions: []model.Competition{competitions[1]}},
	}
	saveQueryFixtures(t, db, &plans)

	assertQueryPage(t, router, admin, filterPath("members"), 3, 2, 1, 3)
	assertQueryPage(t, router, admin, filterPath("members", "name", "张"), 2, 2, 1)
	assertQueryPage(t, router, admin, filterPath("members", "goals", "考研", "goals", "比赛", "direction", "Web", "name", "张", "projectIds", "2"), 1, 1)
	assertQueryPage(t, router, admin, filterPath("members", "projectIds", "1", "major", "计算机"), 2, 2, 1)
	assertQueryPage(t, router, admin, filterPath("members", "goals", "考"), 0)
	assertQueryPage(t, router, admin, filterPath("teachers", "college", "工院", "labTeacher", "true"), 0)
	assertQueryPage(t, router, admin, filterPath("teachers", "college", "工学", "labTeacher", "true"), 1, 1)
	assertQueryPage(t, router, admin, filterPath("competitions", "focus", "true", "grades", "大二", "grades", "大三", "level", "国家"), 1, 1)
	assertQueryPage(t, router, admin, filterPath("competition-records", "yearFrom", "2025", "yearTo", "2025", "level", "国家", "memberIds", "1", "memberIds", "2", "result", "一等奖", "hasResult", "true"), 1, 1)
	assertQueryPage(t, router, admin, filterPath("competition-records", "competitionName", "独立", "statuses", "进行中"), 1, 3)
	assertQueryPage(t, router, admin, filterPath("development-plans", "projectIds", "1", "competitionIds", "1"), 1, 1)

	q := []string{"teacherIds", "1", "memberIds", "2", "memberIds", "3", "competitionIds", "1", "competitionIds", "2", "natures", "比赛", "sort", "name", "order", "asc", "pageSize", "1"}
	assertQueryPage(t, router, admin, filterPath("projects", append(q, "page", "1")...), 2, 1)
	assertQueryPage(t, router, admin, filterPath("projects", append(q, "page", "2")...), 2, 2)
	assertQueryPage(t, router, admin, filterPath("projects", "memberFirst", "3", "pageSize", "1"), 3, 3)
	stock := []string{"stockFrom", "2026-12-01", "stockTo", "2026-12-01", "minQuantity", "4", "model", "Rev_1"}
	assertQueryPage(t, router, admin, filterPath("assets", stock...), 1, 1)
	assertQueryPage(t, router, admin, filterPath("assets", "model", "Rev_1", "sort", "quantity", "order", "asc"), 2, 3, 1)
	w := request(router, "POST", filterPath("assets/export", stock...), []byte("{}"), admin, "application/json")
	book := readExportBook(t, w)
	rows, err := book.GetRows(book.GetSheetName(0))
	if err != nil || len(rows) != 2 || rows[1][1] != "板卡 A" {
		t.Fatalf("filtered export: %v, %v", rows, err)
	}

	longList := []string{}
	for i := 1; i <= 51; i++ {
		longList = append(longList, "memberIds", strconv.Itoa(i))
	}
	for _, path := range []string{
		filterPath("projects", longList...), filterPath("projects", "memberIds", "0"),
		filterPath("assets", "minQuantity", "10", "maxQuantity", "1"),
		filterPath("assets", "stockFrom", "2026-02-30"), filterPath("assets", "stockFrom", "2026-12-03", "stockTo", "2026-12-01"),
		filterPath("projects", "sort", "name DESC; DROP TABLE projects"),
		filterPath("projects", "sort", "name", "order", "desc NULLS FIRST"),
		filterPath("members", "pageSize", "101"), filterPath("members", "page", "100001"),
		filterPath("members", "name", strings.Repeat("a", 161)),
	} {
		if result := request(router, "GET", path, nil, admin, ""); result.Code != 400 {
			t.Fatalf("invalid query %s: %d %s", path, result.Code, result.Body)
		}
	}
	assertQueryPage(t, router, admin, filterPath("members", "name", "' OR 1=1 --"), 0)
	assertQueryPage(t, router, admin, filterPath("projects"), 3, 3, 2, 1)
}

func TestCombinedQueryAuthorization(t *testing.T) {
	db, router := setup(t)
	members := []model.Member{{StudentNo: "001", Name: "自己的档案", Goals: []string{"就业"}}, {StudentNo: "002", Name: "其他成员", Goals: []string{"考研"}, Direction: "hidden-signal"}}
	saveQueryFixtures(t, db, &members)
	teachers := []model.Teacher{{Name: "指导老师"}, {Name: "另一指导老师"}}
	saveQueryFixtures(t, db, &teachers)
	projects := []model.Project{
		{Name: "可见项目", LeaderID: 1, Teachers: []model.TeacherReference{{ID: 1}}},
		{Name: "受限项目", LeaderID: 2, Teachers: []model.TeacherReference{{ID: 2}}},
	}
	saveQueryFixtures(t, db, &projects)
	records := []model.CompetitionRecord{
		{Year: 2025, CustomCompetition: "比赛", ProjectID: &projects[1].ID, Teachers: []model.TeacherReference{{ID: 1}}, Members: []model.Member{members[0]}},
	}
	saveQueryFixtures(t, db, &records)
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	for _, account := range []model.Account{
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &members[0].ID, Enabled: true},
		{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teachers[0].ID, Enabled: true},
	} {
		saveQueryFixtures(t, db, &account)
	}
	member := signIn(t, router, "member")
	teacher := signIn(t, router, "teacher")
	assertQueryPage(t, router, member, filterPath("members", "goals", "就业"), 1, 1)
	assertQueryPage(t, router, member, filterPath("members", "direction", "hidden-signal"), 0)
	assertQueryPage(t, router, member, filterPath("members", "projectIds", "2"), 0)
	assertQueryPage(t, router, teacher, filterPath("members", "projectIds", "2"), 0)
	assertQueryPage(t, router, teacher, filterPath("projects", "name", "受限"), 0)
	assertQueryPage(t, router, teacher, filterPath("competition-records", "yearFrom", "2025", "projectIds", "2"), 0)
	assertQueryPage(t, router, teacher, filterPath("competition-records", "field", "projectId", "q", "受限"), 0)
	for _, tc := range []struct {
		cookie *http.Cookie
		path   string
	}{
		{member, filterPath("assets", "usage", "hidden")}, {member, filterPath("teachers", "inactive", "true")},
		{member, filterPath("competition-records", "projectIds", "2")}, {member, filterPath("system/audit")},
		{teacher, filterPath("members", "goals", "就业")},
	} {
		if result := request(router, "GET", tc.path, nil, tc.cookie, ""); result.Code != 403 {
			t.Fatalf("restricted query %s: %d %s", tc.path, result.Code, result.Body)
		}
	}
}

func TestCompetitionDefaultFocusOrder(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	rows := []model.Competition{
		{Name: "普通竞赛 A"}, {Name: "关注竞赛 A", Focus: true},
		{Name: "普通竞赛 B"}, {Name: "关注竞赛 B", Focus: true},
	}
	saveQueryFixtures(t, db, &rows)
	if err := db.Model(&rows[2]).UpdateColumn("focus", nil).Error; err != nil {
		t.Fatal(err)
	}
	assertQueryPage(t, router, admin, filterPath("competitions", "pageSize", "2"), 4, rows[1].ID, rows[3].ID)
	assertQueryPage(t, router, admin, filterPath("competitions", "pageSize", "2", "page", "2"), 4, rows[0].ID, rows[2].ID)
	assertQueryPage(t, router, admin, filterPath("competitions", "focus", "false"), 2, rows[0].ID, rows[2].ID)
	assertQueryPage(t, router, admin, filterPath("competitions", "sort", "id", "order", "desc"), 4, rows[3].ID, rows[2].ID, rows[1].ID, rows[0].ID)
}

func TestSystemCombinedQueriesAndIndexPlans(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "007", Name: "测试账号"}
	saveQueryFixtures(t, db, &member)
	registered := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Base: model.Base{CreatedAt: registered}, Username: "filter-user", PasswordHash: string(hash), Role: model.MemberRole,
		IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true, LastLoginAt: &registered}
	saveQueryFixtures(t, db, &account)
	unregistered := model.Member{StudentNo: "008", Name: "未注册成员"}
	saveQueryFixtures(t, db, &unregistered)
	entry := model.Audit{Base: model.Base{CreatedAt: registered}, Actor: "filter-admin", Role: model.Admin, Module: "projects", Action: "update", ObjectID: 7, Result: "success"}
	saveQueryFixtures(t, db, &entry)
	assertQueryPage(t, router, admin, filterPath("system/accounts", "identityType", "MEMBER", "identityNumber", "007", "role", "ADMIN", "role", "MEMBER",
		"createdFrom", "2026-12-01T12:00:00+08:00", "loginBefore", "2026-12-01T04:00:01Z", "sort", "username"), 1, account.ID)
	assertQueryPage(t, router, admin, filterPath("system/audit", "module", "projects", "actor", "filter", "objectId", "7",
		"createdFrom", "2026-12-01T04:00:00Z", "createdBefore", "2026-12-02T00:00:00Z", "sort", "createdAt"), 1, entry.ID)
	assertQueryPage(t, router, admin, filterPath("system/audit", "objectId", "7", "createdBefore", "2026-12-01T04:00:00Z"), 0)
	assertQueryPage(t, router, admin, filterPath("registration-codes", "identityType", "MEMBER", "status", "UNISSUED", "inactive", "false"), 1, unregistered.ID)
	assertQueryPage(t, router, admin, filterPath("system/dictionary/members.goals/items", "label", "考", "enabled", "true", "pageSize", "1", "sort", "order"), 1)

	for range 2 {
		if err := service.MigrateQueryIndexes(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		sql, index string
		arg        any
	}{
		{"SELECT id FROM projects WHERE id IN (SELECT project_id FROM project_members WHERE member_id IN (?, 2))", "project_members_by_member", 1},
		{"SELECT id FROM competition_records WHERE id IN (SELECT competition_record_id FROM competition_record_members WHERE member_id IN (?, 2))", "record_members_by_member", 1},
		{"SELECT id FROM assets WHERE stock_date >= ?", "assets_by_stock_date", "2026-12-01"},
		{"SELECT id FROM audits WHERE julianday(created_at) >= julianday(?)", "audits_by_created_day", "2026-12-01T00:00:00Z"},
	} {
		var plan []struct{ Detail string }
		err := db.Raw("EXPLAIN QUERY PLAN "+tc.sql, tc.arg).Scan(&plan).Error
		used := false
		for _, row := range plan {
			used = used || strings.Contains(row.Detail, tc.index)
		}
		if err != nil || !used {
			t.Fatalf("expected index %s: %+v %v", tc.index, plan, err)
		}
		t.Logf("%s: %+v", tc.index, plan)
	}
}
