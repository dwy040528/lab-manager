package handler

import (
	"bytes"
	"encoding/json"
	"github.com/glebarez/sqlite"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"testing/fstest"
)

func setup(t *testing.T) (*gorm.DB, http.Handler) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.Teacher{}, &model.Member{}, &model.Asset{}, &model.Competition{}, &model.Project{}, &model.CompetitionRecord{}, &model.DevelopmentPlan{}); err != nil {
		t.Fatal(err)
	}
	if err = service.MigrateAccounts(db); err != nil {
		t.Fatal(err)
	}
	if err = service.MigrateDictionaries(db); err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	db.Create(&model.Account{Username: "admin", PasswordHash: string(hash), Role: model.Admin, Enabled: true})
	return db, New(db).Routes(os.DirFS(t.TempDir()))
}

func TestStaticFilesAndSPAFallback(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte("<html>embedded</html>")}, "assets/app.js": {Data: []byte("console.log('ok')")}}
	r := New(nil).Routes(assets)
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/", 200, "embedded"}, {"/projects/1", 200, "embedded"}, {"/assets/app.js", 200, "console.log"},
		{"/assets/missing.js", 404, ""}, {"/api/unknown", 404, "接口不存在"},
	} {
		w := request(r, "GET", tc.path, nil, nil, "")
		if w.Code != tc.status || !bytes.Contains(w.Body.Bytes(), []byte(tc.body)) {
			t.Fatalf("%s: status %d body %s", tc.path, w.Code, w.Body)
		}
	}
}
func request(r http.Handler, method, path string, body []byte, cookie *http.Cookie, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
		req.Header.Set("X-CSRF-Token", digest("csrf:"+cookie.Value))
	}
	req.Header.Set("Origin", "http://example.com")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func TestAuthAndExcelTransaction(t *testing.T) {
	db, r := setup(t)
	if w := request(r, "POST", "/api/members", []byte(`{}`), nil, "application/json"); w.Code != 401 {
		t.Fatalf("匿名写入状态: %d", w.Code)
	}
	login := request(r, "POST", "/api/auth/login", []byte(`{"username":"admin","password":"password123"}`), nil, "application/json")
	if login.Code != 200 || len(login.Result().Cookies()) == 0 {
		t.Fatalf("登录失败: %s", login.Body)
	}
	cookie := login.Result().Cookies()[0]
	book := excelize.NewFile()
	for i, c := range schemas["members"] {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		book.SetCellStr("Sheet1", cell, c.title)
	}
	for i, v := range []string{"", "001", "计算机", "张三", "就业", "", "Go", "正式", "", ""} {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		book.SetCellStr("Sheet1", cell, v)
	}
	buf, _ := book.WriteToBuffer()
	book.Close()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	f, _ := mw.CreateFormFile("file", "members.xlsx")
	f.Write(buf.Bytes())
	mw.WriteField("mode", "create")
	mw.Close()
	payload := body.Bytes()
	preview := request(r, "POST", "/api/members/import/preview", payload, cookie, mw.FormDataContentType())
	if preview.Code != 200 {
		t.Fatalf("预览失败: %s", preview.Body)
	}
	var result struct {
		Valid  int   `json:"valid"`
		Errors []any `json:"errors"`
	}
	json.Unmarshal(preview.Body.Bytes(), &result)
	if result.Valid != 1 || len(result.Errors) != 0 {
		t.Fatalf("预览结果: %s", preview.Body)
	}
	var count int64
	db.Model(&model.Member{}).Count(&count)
	if count != 0 {
		t.Fatal("预览不应写入")
	}
	commit := request(r, "POST", "/api/members/import", payload, cookie, mw.FormDataContentType())
	if commit.Code != 200 {
		t.Fatal(commit.Body)
	}
	db.Model(&model.Member{}).Count(&count)
	if count != 1 {
		t.Fatalf("导入数量: %d，响应 %s", count, commit.Body)
	}
	dup := request(r, "POST", "/api/members/import", payload, cookie, mw.FormDataContentType())
	if !bytes.Contains(dup.Body.Bytes(), []byte("已存在")) {
		t.Fatalf("重复记录未报错: %s", dup.Body)
	}
}

func excelPayload(t *testing.T, kind string, rows []map[string]string, mode string) ([]byte, string) {
	t.Helper()
	book := excelize.NewFile()
	defer book.Close()
	for i, col := range schemas[kind] {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		book.SetCellStr("Sheet1", cell, col.title)
		for j, row := range rows {
			cell, _ = excelize.CoordinatesToCellName(i+1, j+2)
			book.SetCellStr("Sheet1", cell, row[col.key])
		}
	}
	buf, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	f, _ := mw.CreateFormFile("file", "test.xlsx")
	f.Write(buf.Bytes())
	mw.WriteField("mode", mode)
	mw.Close()
	return body.Bytes(), mw.FormDataContentType()
}

func TestExcelCreateIgnoresSourceID(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	original := model.Asset{Base: model.Base{ID: 1}, Name: "现有资产"}
	if err := db.Create(&original).Error; err != nil {
		t.Fatal(err)
	}
	rows := []map[string]string{
		{"id": "9000", "name": "来源 ID 不存在"},
		{"id": "1", "name": "来源 ID 与现有记录相同"},
		{"id": "外部编号", "name": "来源 ID 非数字"},
	}
	body, contentType := excelPayload(t, "assets", append(rows, map[string]string{"id": "9001"}), "create")
	preview := request(router, "POST", "/api/assets/import/preview", body, admin, contentType)
	if preview.Code != 200 || !bytes.Contains(preview.Body.Bytes(), []byte(`"valid":3`)) || bytes.Contains(preview.Body.Bytes(), []byte(`"ID"`)) {
		t.Fatalf("仅新增预校验应忽略来源 ID: %d %s", preview.Code, preview.Body)
	}
	var count int64
	if err := db.Model(&model.Asset{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("预校验应回滚新增记录: count=%d err=%v", count, err)
	}
	imported := request(router, "POST", "/api/assets/import", body, admin, contentType)
	if imported.Code != 200 || !bytes.Contains(imported.Body.Bytes(), []byte(`"imported":true`)) {
		t.Fatalf("仅新增导入失败: %d %s", imported.Code, imported.Body)
	}
	var assets []model.Asset
	if err := db.Order("id").Find(&assets).Error; err != nil || len(assets) != 4 {
		t.Fatalf("导入应新增三条记录: count=%d err=%v", len(assets), err)
	}
	if assets[0].Name != original.Name {
		t.Fatalf("导入覆盖了现有资产: %+v", assets[0])
	}
	for i, row := range rows {
		asset := assets[i+1]
		if asset.ID != uint(i+2) || asset.Name != row["name"] {
			t.Fatalf("新增记录未获得数据库分配的 ID: %+v", asset)
		}
	}

	body, contentType = excelPayload(t, "assets", rows[:1], "upsert")
	preview = request(router, "POST", "/api/assets/import/preview", body, admin, contentType)
	if preview.Code != 200 || !bytes.Contains(preview.Body.Bytes(), []byte("指定的 ID 不存在")) {
		t.Fatalf("新增或更新仍须校验填写的 ID: %d %s", preview.Code, preview.Body)
	}
}

func TestAllExcelModules(t *testing.T) {
	db, r := setup(t)
	login := request(r, "POST", "/api/auth/login", []byte(`{"username":"admin","password":"password123"}`), nil, "application/json")
	cookie := login.Result().Cookies()[0]
	cases := []struct {
		kind string
		row  map[string]string
	}{
		{"members", map[string]string{"studentNo": "001", "name": "张三", "major": "计算机", "skills": "Go、Python", "role": "正式"}},
		{"teachers", map[string]string{"name": "李老师", "staffNo": "T001", "email": "teacher@example.test", "college": "计算机学院", "labTeacher": "是"}},
		{"assets", map[string]string{"name": "电脑", "stockDate": "2026-01-01"}},
		{"competitions", map[string]string{"name": "比赛", "track": "软件", "majorMode": "全专业"}},
		{"projects", map[string]string{"name": "项目", "leaderId": "001", "teachers": "李老师", "progress": "开发中", "competitions": "1"}},
		{"competition-records", map[string]string{"year": "2026", "competitionId": "1", "status": "进行中", "members": "001", "projectMode": "已有项目", "projectId": "1", "teachers": "1"}},
		{"development-plans", map[string]string{"memberId": "001", "projects": "1", "competitions": "1", "notes": "计划备注"}},
	}
	for _, tc := range cases {
		body, ct := excelPayload(t, tc.kind, []map[string]string{tc.row}, "create")
		w := request(r, "POST", "/api/"+tc.kind+"/import", body, cookie, ct)
		if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"imported":true`)) {
			t.Fatalf("%s 导入失败: %s", tc.kind, w.Body)
		}
		out := request(r, "GET", "/api/"+tc.kind+"/export", nil, cookie, "")
		if out.Code != 200 {
			t.Fatalf("%s 导出失败: %s", tc.kind, out.Body)
		}
		book, err := excelize.OpenReader(bytes.NewReader(out.Body.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := book.GetRows("Sheet1")
		book.Close()
		if err != nil || len(rows) != 2 || rows[1][0] != "1" {
			t.Fatalf("%s 导出 ID 异常: %v %v", tc.kind, rows, err)
		}
		if tc.kind == "development-plans" && (len(rows[0]) < 5 || len(rows[1]) < 5 || rows[0][4] != "备注" || rows[1][4] != "计划备注") {
			t.Fatalf("发展方向备注未导出: %v", rows)
		}
	}
	var p model.Project
	db.Preload("Teachers").Preload("Competitions").First(&p, 1)
	if len(p.Teachers) != 1 || len(p.Competitions) != 1 {
		t.Fatal("导入项目未建立关联")
	}
	var plan model.DevelopmentPlan
	db.Preload("Projects").Preload("Competitions").First(&plan, 1)
	if len(plan.Projects) != 1 || len(plan.Competitions) != 1 || plan.Notes != "计划备注" {
		t.Fatal("导入规划未保存关联或备注")
	}
	body, ct := excelPayload(t, "assets", []map[string]string{{"name": "新资产"}, {"name": "", "model": "无名称"}}, "create")
	w := request(r, "POST", "/api/assets/import", body, cookie, ct)
	var n int64
	db.Model(&model.Asset{}).Count(&n)
	if n != 1 || bytes.Contains(w.Body.Bytes(), []byte(`"imported":true`)) {
		t.Fatalf("错误批次没有回滚: %s", w.Body)
	}
}

func TestCRUDAllModules(t *testing.T) {
	_, r := setup(t)
	login := request(r, "POST", "/api/auth/login", []byte(`{"username":"admin","password":"password123"}`), nil, "application/json")
	cookie := login.Result().Cookies()[0]
	cases := []struct{ kind, body string }{
		{"members", `{"studentNo":"001","name":"张三","major":"软件","role":"正式"}`},
		{"assets", `{"name":"设备","quantity":0}`},
		{"teachers", `{"name":"李老师","staffNo":"T001","college":"计算机学院","email":"teacher@example.test","labTeacher":true}`},
		{"competitions", `{"name":"比赛","track":"软件","majorMode":"全专业"}`},
		{"projects", `{"name":"项目","leaderId":1,"progress":"开发中","teachers":[{"id":1}],"competitions":[{"id":1}]}`},
		{"competition-records", `{"year":2026,"competitionId":1,"status":"进行中","projectMode":"已有项目","projectId":1,"teachers":[{"id":1}],"members":[{"id":1}]}`},
		{"development-plans", `{"memberId":1,"projects":[{"id":1}],"competitions":[{"id":1}]}`},
	}
	for _, tc := range cases {
		for _, method := range []string{"POST", "PUT"} {
			path := "/api/" + tc.kind
			if method == "PUT" {
				path += "/1"
			}
			w := request(r, method, path, []byte(tc.body), cookie, "application/json")
			if w.Code != 200 {
				t.Fatalf("%s %s: %s", method, path, w.Body)
			}
		}
		w := request(r, "GET", "/api/"+tc.kind+"/1", nil, nil, "")
		if w.Code != 401 {
			t.Fatalf("匿名访问 %s: %d", tc.kind, w.Code)
		}
		w = request(r, "GET", "/api/"+tc.kind+"/1", nil, cookie, "")
		if w.Code != 200 {
			t.Fatalf("登录后访问 %s: %s", tc.kind, w.Body)
		}
	}
	adminTeachers := request(r, "GET", "/api/teachers?q="+url.QueryEscape("计算机学院"), nil, cookie, "")
	if adminTeachers.Code != 200 || !bytes.Contains(adminTeachers.Body.Bytes(), []byte(`"college":"计算机学院"`)) {
		t.Fatalf("学院字段不可搜索: %s", adminTeachers.Body)
	}
	for i := len(cases) - 1; i >= 0; i-- {
		w := request(r, "DELETE", "/api/"+cases[i].kind+"/1", nil, cookie, "")
		if w.Code != 200 {
			t.Fatalf("删除 %s: %s", cases[i].kind, w.Body)
		}
	}
}

func TestMembersSortedBeforePagination(t *testing.T) {
	db, router := setup(t)
	cookie := signIn(t, router, "admin")
	members := []model.Member{
		{StudentNo: "200", Role: "负责人"},
		{StudentNo: "030", Role: "正式"},
		{StudentNo: "100", Role: "负责人"},
		{StudentNo: "010", Role: "助理"},
	}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	response := request(router, "GET", "/api/members?page=2&pageSize=2", nil, cookie, "")
	var page struct {
		Items []model.Member `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || response.Code != 200 ||
		len(page.Items) != 2 || page.Items[0].StudentNo != "010" || page.Items[1].StudentNo != "030" {
		t.Fatalf("第二页排序不符合预期: %s", response.Body)
	}
	response = request(router, "GET", "/api/members?pageSize=2", nil, cookie, "")
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || response.Code != 200 ||
		len(page.Items) != 2 || page.Items[0].StudentNo != "100" || page.Items[1].StudentNo != "200" {
		t.Fatalf("第一页排序不符合预期: %s", response.Body)
	}
}

func TestDashboardFormalMembersIncludeLeaders(t *testing.T) {
	db, router := setup(t)
	cookie := signIn(t, router, "admin")
	members := []model.Member{
		{StudentNo: "001", Role: "负责人"},
		{StudentNo: "002", Role: "正式"},
		{StudentNo: "003", Role: "待考核"},
	}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	response := request(router, "GET", "/api/dashboard", nil, cookie, "")
	var counts map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &counts); err != nil || response.Code != 200 ||
		string(counts["formal"]) != "2" || string(counts["probation"]) != "1" {
		t.Fatalf("成员统计不符合预期: %s", response.Body)
	}
}

func TestCompetitionMajorFilterAndReverseRoute(t *testing.T) {
	db, r := setup(t)
	cookie := signIn(t, r, "admin")
	custom := model.Competition{Name: "Custom majors", Track: "Software", MajorMode: "自定义", Majors: []string{"软件工程", "人工智能"}}
	if err := db.Create(&custom).Error; err != nil {
		t.Fatal(err)
	}
	list := request(r, "GET", "/api/competitions?field=majorMode&q="+url.QueryEscape("软件工程"), nil, cookie, "")
	if list.Code != 200 || !bytes.Contains(list.Body.Bytes(), []byte("Custom majors")) {
		t.Fatal(list.Body)
	}
	detail := request(r, "GET", "/api/competitions/1", nil, cookie, "")
	if detail.Code != 200 || !bytes.Contains(detail.Body.Bytes(), []byte("人工智能")) {
		t.Fatal(detail.Body)
	}
	reverse := request(r, "GET", "/api/competitions/1/related", nil, cookie, "")
	if reverse.Code != 404 {
		t.Fatal(reverse.Code)
	}
}

func TestTeacherWorkbookCreateIgnoresSourceID(t *testing.T) {
	db, r := setup(t)
	cookie := signIn(t, r, "admin")
	rows := []map[string]string{{"id": "42", "staffNo": "T042", "name": "Imported Teacher", "college": "Engineering", "labTeacher": "是"}}
	body, ct := excelPayload(t, "teachers", rows, "create")
	for _, endpoint := range []string{"/api/teachers/import/preview", "/api/teachers/import"} {
		res := request(r, "POST", endpoint, body, cookie, ct)
		if res.Code != 200 || !bytes.Contains(res.Body.Bytes(), []byte(`"valid":1`)) || !bytes.Contains(res.Body.Bytes(), []byte(`"errors":[]`)) {
			t.Fatalf("%s: %d %s", endpoint, res.Code, res.Body)
		}
	}
	var teacher model.Teacher
	if err := db.Take(&teacher).Error; err != nil || teacher.ID != 1 || teacher.Name != "Imported Teacher" {
		t.Fatalf("imported teacher: %+v %v", teacher, err)
	}
	rows[0]["id"] = "1"
	rows[0]["name"] = "Updated Teacher"
	body, ct = excelPayload(t, "teachers", rows, "upsert")
	res := request(r, "POST", "/api/teachers/import", body, cookie, ct)
	if res.Code != 200 || !bytes.Contains(res.Body.Bytes(), []byte(`"imported":true`)) {
		t.Fatal(res.Body)
	}
	if err := db.Take(&teacher, 1).Error; err != nil || teacher.Name != "Updated Teacher" {
		t.Fatalf("updated teacher: %+v %v", teacher, err)
	}
}
