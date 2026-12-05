package handler

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

func TestDynamicDictionaryLifecycle(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		response := request(router, method, "/api"+path, []byte(body), admin, "application/json")
		if response.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, response.Code, status, response.Body)
		}
		return response
	}

	response := call("GET", "/system/dictionary/types", "", 200)
	if !bytes.Contains(response.Body.Bytes(), []byte("成员发展目标")) {
		t.Fatal(response.Body)
	}
	goals := "/system/dictionary/members.goals/items"
	call("POST", goals, `{"value":"grad_research","label":"科研","order":0,"note":"成员使用"}`, 200)
	var option model.DictionaryItem
	if err := db.Take(&option, "type_code = ? AND value = ?", service.MemberGoals, "grad_research").Error; err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("%s/%d", goals, option.ID)
	call("POST", goals, `{"value":"duplicate","label":"科研","order":1}`, 409)
	call("DELETE", fmt.Sprintf("/system/dictionary/projects.natures/items/%d", option.ID), "", 404)

	call("POST", "/members", `{"studentNo":"201","name":"学生","major":"工学","goals":["grad_research"],"role":"正式"}`, 200)
	var member model.Member
	if err := db.Take(&member, "student_no = ?", "201").Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{
		Username: "student", PasswordHash: string(hash), Role: model.MemberRole,
		IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true,
	}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	student := signIn(t, router, "student")
	if r := request(router, "PATCH", "/api"+path+"/status", []byte(`{"enabled":false}`), student, "application/json"); r.Code != 403 {
		t.Fatalf("member status change: %d %s", r.Code, r.Body)
	}
	if r := request(router, "GET", "/api"+goals, nil, student, ""); r.Code != 403 {
		t.Fatalf("member management list: %d %s", r.Code, r.Body)
	}

	call("PUT", path, `{"value":"grad_research","label":"学术研究","order":1,"note":"更名"}`, 200)
	call("PUT", path, `{"value":"changed","label":"学术研究","order":1}`, 409)
	call("DELETE", path, "", 409)
	call("POST", goals, `{"value":"grad_research_more","label":"研究进阶","order":2}`, 200)
	call("POST", "/members", `{"studentNo":"203","name":"另一位学生","major":"工学","goals":["grad_research_more"],"role":"正式"}`, 200)
	for _, value := range []string{"grad_research", "%E5%AD%A6%E6%9C%AF%E7%A0%94%E7%A9%B6"} {
		filtered := call("GET", "/members?field=goals&q="+value, "", 200)
		if !bytes.Contains(filtered.Body.Bytes(), []byte(`"studentNo":"201"`)) || bytes.Contains(filtered.Body.Bytes(), []byte(`"studentNo":"203"`)) {
			t.Fatal(filtered.Body)
		}
	}
	found := call("GET", goals, "", 200)
	if !bytes.Contains(found.Body.Bytes(), []byte(`"references":1`)) {
		t.Fatal(found.Body)
	}

	template := call("GET", "/members/template", "", 200)
	book, err := excelize.OpenReader(bytes.NewReader(template.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	rows, err := book.GetRows("字典选项")
	if err != nil || !slices.ContainsFunc(rows, func(row []string) bool {
		return len(row) == 3 && row[1] == "grad_research" && row[2] == "学术研究"
	}) {
		t.Fatalf("template choices: %v, %v", rows, err)
	}

	call("PATCH", path+"/status", `{"enabled":false}`, 200)
	response = call("GET", "/dictionary", "", 200)
	if !bytes.Contains(response.Body.Bytes(), []byte(`"value":"grad_research","label":"学术研究","order":1,"enabled":false`)) {
		t.Fatal(response.Body)
	}
	call("POST", "/members", `{"studentNo":"202","name":"新人","major":"工学","goals":["grad_research"],"role":"正式"}`, 400)
	for _, number := range []string{"201", "202"} {
		row := map[string]string{"studentNo": number, "name": "学生", "major": "工学", "role": "正式", "goals": "grad_research"}
		body, contentType := excelPayload(t, "members", []map[string]string{row}, "upsert")
		imported := request(router, "POST", "/api/members/import", body, admin, contentType)
		marker := `"imported":false`
		if number == "201" {
			marker = `"imported":true`
		}
		if imported.Code != 200 || !bytes.Contains(imported.Body.Bytes(), []byte(marker)) {
			t.Fatalf("import %s: %d %s", number, imported.Code, imported.Body)
		}
	}

	for _, body := range []string{`{"goals":["grad_research"],"direction":"保留历史值"}`, `{"goals":[]}`} {
		if r := request(router, "PATCH", "/api/profile", []byte(body), student, "application/json"); r.Code != 200 {
			t.Fatalf("profile: %d %s", r.Code, r.Body)
		}
	}
	if r := request(router, "PATCH", "/api/profile", []byte(`{"goals":["grad_research"]}`), student, "application/json"); r.Code != 400 {
		t.Fatalf("profile reselected disabled value: %d %s", r.Code, r.Body)
	}
	call("PUT", path, `{"value":"academic","label":"学术研究","order":1}`, 200)
	call("PATCH", path+"/status", `{"enabled":true}`, 200)
	call("DELETE", path, "", 200)
	if err := service.MigrateDictionaries(db); err != nil {
		t.Fatal(err)
	}
	call("DELETE", path, "", 404)

	status := "/system/dictionary/competition-records.status/items"
	call("POST", status, `{"value":"unexpected","label":"未知","order":0}`, 400)
	var fixed model.DictionaryItem
	if err := db.Take(&fixed, "type_code = ? AND value = ?", service.RecordStatus, "已完成").Error; err != nil {
		t.Fatal(err)
	}
	statusItem := fmt.Sprintf("%s/%d", status, fixed.ID)
	call("PUT", statusItem, `{"value":"unexpected","label":"结项","order":0}`, 400)
	call("PATCH", statusItem+"/status", `{"enabled":false}`, 400)
	call("DELETE", statusItem, "", 400)
	call("PUT", statusItem, `{"value":"已完成","label":"结项","order":0}`, 200)

	var audit []model.Audit
	if err := db.Where("module = ? AND object_id = ?", "dictionary", option.ID).Find(&audit).Error; err != nil {
		t.Fatal(err)
	}
	outcomes := map[string]bool{}
	for _, entry := range audit {
		outcomes[entry.Action+"/"+entry.Result] = true
		if entry.Action == "update-item" && entry.Result == "success" && (entry.Before == "" || entry.After == "") {
			t.Fatalf("missing audit snapshots: %+v", entry)
		}
	}
	for _, expected := range []string{"create-item/success", "update-item/success", "set-item-status/success", "delete-item/failure", "delete-item/success"} {
		if !outcomes[expected] {
			t.Errorf("missing audit entry %s", expected)
		}
	}
}

func TestProjectNatureDictionary(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "211", Name: "项目负责人"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	path := "/api/system/dictionary/projects.natures/items"
	if r := request(router, "POST", path, []byte(`{"value":"community","label":"公益","order":0}`), admin, "application/json"); r.Code != 200 {
		t.Fatal(r.Body)
	}
	payload := []byte(fmt.Sprintf(`{"name":"社区项目","leaderId":%d,"progress":"开发中","natures":["community"]}`, member.ID))
	if r := request(router, "POST", "/api/projects", payload, admin, "application/json"); r.Code != 200 {
		t.Fatal(r.Body)
	}
	var item model.DictionaryItem
	if err := db.Take(&item, "type_code = ? AND value = ?", service.ProjectNatures, "community").Error; err != nil {
		t.Fatal(err)
	}
	if r := request(router, "DELETE", fmt.Sprintf("%s/%d", path, item.ID), nil, admin, ""); r.Code != 409 {
		t.Fatal(r.Body)
	}
}

func TestRestoreV1MigratesDictionaryAndKeepsBusinessValues(t *testing.T) {
	db, _ := setup(t)
	member := model.Member{StudentNo: "303", Name: "Legacy", Goals: []string{"就业", "旧目标"}}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	plan := model.DevelopmentPlan{MemberID: member.ID}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	setting := model.Setting{Key: "dictionary:members.goals", Value: `[
		{"value":"就业","label":"求职","order":3},{"value":"考研","label":"升学","order":0},
		{"value":"比赛","label":"比赛","order":1},{"value":"其他","label":"其他","order":2}
	]`}
	if err := db.Create(&setting).Error; err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "legacy.db")
	if err := db.Exec("VACUUM INTO ?", path).Error; err != nil {
		t.Fatal(err)
	}
	legacy, closeLegacy, err := openBackup(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer closeLegacy()
	for _, sql := range []string{"DROP TABLE dictionary_items", "DROP TABLE dictionary_types", "ALTER TABLE development_plans DROP COLUMN notes", "PRAGMA user_version = 1"} {
		if err := legacy.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := validateBackup(legacy); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return restoreTables(tx, legacy) }); err != nil {
		t.Fatal(err)
	}
	if err := service.MigrateDictionaries(db); err != nil {
		t.Fatal(err)
	}
	items, err := service.DictionaryItems(db, service.MemberGoals)
	if err != nil || len(items) != 5 || items[0].Value != "考研" || items[3].Value != "就业" || items[3].Label != "求职" || items[4].Value != "旧目标" || items[4].Enabled {
		t.Fatalf("migrated dictionary: %+v, %v", items, err)
	}
	var restored model.Member
	if err := db.Take(&restored, member.ID).Error; err != nil || snapshot(restored.Goals) != snapshot(member.Goals) {
		t.Fatalf("restored member: %+v, %v", restored, err)
	}
	if err := service.ValidateDictionaryChoices(db, service.MemberGoals, member.ID, restored.Goals); err != nil {
		t.Fatal(err)
	}
	var restoredPlan model.DevelopmentPlan
	if err := db.Take(&restoredPlan, plan.ID).Error; err != nil || restoredPlan.MemberID != member.ID || restoredPlan.Notes != "" {
		t.Fatalf("restored development plan: %+v, %v", restoredPlan, err)
	}
}
