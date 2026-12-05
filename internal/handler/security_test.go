package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/xuri/excelize/v2"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"testing"

	"golang.org/x/crypto/bcrypt"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

func signIn(t *testing.T, router http.Handler, username string) *http.Cookie {
	t.Helper()
	response := request(router, "POST", "/api/auth/login", []byte(`{"username":"`+username+`","password":"password123"}`), nil, "application/json")
	if response.Code != 200 {
		t.Fatalf("login: %d %s", response.Code, response.Body)
	}
	return response.Result().Cookies()[0]
}

func TestRestoreKeepsCurrentAccessAndAudit(t *testing.T) {
	db, r := setup(t)
	owner := signIn(t, r, "admin")
	item := model.DictionaryItem{TypeCode: service.MemberGoals, Value: "lab-research", Label: "实验室研究", Enabled: true}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	member := model.Member{StudentNo: "20260001", Name: "Original", Major: "Engineering", Goals: []string{item.Value}}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	backup := request(r, "POST", "/api/system/backup", nil, owner, "")
	if backup.Code != 200 {
		t.Fatalf("backup: %d %s", backup.Code, backup.Body)
	}
	if err := db.Model(&member).Update("name", "Changed").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&item).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "backup.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(backup.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = writer.WriteField("password", "password123"); err != nil {
		t.Fatal(err)
	}
	if err = writer.WriteField("confirm", "true"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	restore := request(r, "POST", "/api/system/restore", upload.Bytes(), owner, writer.FormDataContentType())
	if restore.Code != 200 {
		t.Fatalf("restore: %d %s", restore.Code, restore.Body)
	}
	if err = db.Take(&member).Error; err != nil || member.Name != "Original" {
		t.Fatalf("member: %+v %v", member, err)
	}
	if err = db.Take(&item).Error; err != nil || !item.Enabled || item.Value != member.Goals[0] {
		t.Fatalf("restored dictionary item: %+v %v", item, err)
	}
	if response := request(r, "GET", "/api/system/audit", nil, owner, ""); response.Code != 401 {
		t.Fatal(response.Code)
	}
	response := request(r, "GET", "/api/system/audit", nil, signIn(t, r, "admin"), "")
	if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte(`"action":"backup"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"action":"restore"`)) {
		t.Fatal(response.Body)
	}
}

func TestLoginRateLimit(t *testing.T) {
	_, r := setup(t)
	for range 5 {
		response := request(r, "POST", "/api/auth/login", []byte(`{"username":"admin","password":"incorrect"}`), nil, "application/json")
		if response.Code != 401 {
			t.Fatalf("bad login: %d", response.Code)
		}
	}
	for _, body := range []string{`{"username":"admin","password":"password123"}`, `{"username":"different","password":"password123"}`} {
		response := request(r, "POST", "/api/auth/login", []byte(body), nil, "application/json")
		if response.Code != 429 {
			t.Fatalf("rate limit: %d", response.Code)
		}
	}
}

func TestFailedAuditRollsBackSystemChange(t *testing.T) {
	db, r := setup(t)
	owner := signIn(t, r, "admin")
	if err := db.Exec("CREATE TRIGGER fail_success_audit BEFORE INSERT ON audits WHEN NEW.result = 'success' BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	response := request(r, "PUT", "/api/system/settings", []byte(`{"title":"Changed title"}`), owner, "application/json")
	if response.Code == 200 {
		t.Fatal("update succeeded without a success audit")
	}
	var count int64
	if err := db.Model(&model.Setting{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("settings: %d %v", count, err)
	}
	var entry model.Audit
	if err := db.Take(&entry, "action = ?", "update").Error; err != nil || entry.Result != "failure" {
		t.Fatalf("audit: %+v %v", entry, err)
	}
}

func TestAgentCannotManageAccounts(t *testing.T) {
	db, r := setup(t)
	member := model.Member{StudentNo: "01", Name: "Agent", Major: "Engineering"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	a := model.Account{Username: "agent", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, r, "agent")
	for _, path := range []string{"/api/system/accounts", "/api/system/audit"} {
		if res := request(r, "GET", path, nil, cookie, ""); res.Code != 403 {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
	}
}
func TestRegistrationAndSessionRevocation(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "001", Name: "Member", Major: "Computing"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	issued := request(router, "POST", "/api/registration-codes/MEMBER/1", nil, admin, "application/json")
	if issued.Code != 200 {
		t.Fatalf("issue: %d %s", issued.Code, issued.Body)
	}
	var code struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(issued.Body.Bytes(), &code); err != nil {
		t.Fatal(err)
	}
	payload := func(name, username string) []byte {
		b, _ := json.Marshal(map[string]string{"identityType": "MEMBER", "number": "001", "name": name, "code": code.Code, "username": username, "password": "password123", "confirmPassword": "password123"})
		return b
	}
	if res := request(router, "POST", "/api/auth/register", payload("Wrong", "student"), nil, "application/json"); res.Code == 201 {
		t.Fatal("mismatched name accepted")
	}
	if res := request(router, "POST", "/api/auth/register", payload("Member", "student"), nil, "application/json"); res.Code != 201 {
		t.Fatalf("register: %d %s", res.Code, res.Body)
	}
	if res := request(router, "POST", "/api/auth/register", payload("Member", "second"), nil, "application/json"); res.Code == 201 {
		t.Fatal("code reused")
	}
	student := signIn(t, router, "student")
	if res := request(router, "GET", "/api/system/accounts", nil, student, ""); res.Code != 403 {
		t.Fatalf("member accessed accounts: %d", res.Code)
	}
	if res := request(router, "POST", "/api/system/accounts/2/disable", nil, admin, "application/json"); res.Code != 200 {
		t.Fatalf("disable: %d %s", res.Code, res.Body)
	}
	if res := request(router, "GET", "/api/dashboard", nil, student, ""); res.Code != 401 {
		t.Fatalf("disabled session: %d", res.Code)
	}
}
func TestHandoverRevokesBothSessions(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	people := []model.Member{{StudentNo: "01", Name: "Owner", Major: "CS"}, {StudentNo: "02", Name: "Successor", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	successor := model.Account{Username: "successor", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &people[1].ID, Enabled: true}
	if err := db.Create(&successor).Error; err != nil {
		t.Fatal(err)
	}
	other := signIn(t, router, "successor")
	if r := request(router, "POST", "/api/system/accounts/1/disable", nil, owner, "application/json"); r.Code != 403 {
		t.Fatalf("disabled admin: %d", r.Code)
	}
	if r := request(router, "POST", "/api/system/handover/bind", []byte(`{"memberId":1,"password":"password123"}`), owner, "application/json"); r.Code != 200 {
		t.Fatalf("bind: %d %s", r.Code, r.Body)
	}
	owner = signIn(t, router, "admin")
	if r := request(router, "POST", "/api/system/handover", []byte(`{"accountId":2,"password":"wrong","previousRole":"AGENT","confirm":true}`), owner, "application/json"); r.Code == 200 {
		t.Fatal("wrong password accepted")
	}
	r := request(router, "POST", "/api/system/handover", []byte(`{"accountId":2,"password":"password123","previousRole":"AGENT","confirm":true}`), owner, "application/json")
	if r.Code != 200 {
		t.Fatalf("handover: %d %s", r.Code, r.Body)
	}
	for _, cookie := range []*http.Cookie{owner, other} {
		if r := request(router, "GET", "/api/dashboard", nil, cookie, ""); r.Code != 401 {
			t.Fatalf("session still valid: %d", r.Code)
		}
	}
	var accounts []model.Account
	if err := db.Order("id").Find(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 2 || accounts[0].Role != model.Agent || accounts[1].Role != model.Admin {
		t.Fatalf("roles: %+v", accounts)
	}
	var audit model.Audit
	if err := db.Where("action = ? AND result = ?", "transfer", "success").Take(&audit).Error; err != nil || audit.Before == "" || audit.After == "" {
		t.Fatalf("audit: %+v %v", audit, err)
	}
	var before, after []model.Account
	if json.Unmarshal([]byte(audit.Before), &before) != nil || json.Unmarshal([]byte(audit.After), &after) != nil ||
		len(before) != 2 || len(after) != 2 || before[0].Role != model.Admin || before[1].Role != model.MemberRole ||
		after[0].Role != model.Agent || after[1].Role != model.Admin {
		t.Fatalf("handover audit does not capture roles: before=%s after=%s", audit.Before, audit.After)
	}
}
func TestConcurrentRegistrationSingleUse(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "009", Name: "Member", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	issued := request(router, "POST", "/api/registration-codes/MEMBER/1", nil, admin, "")
	var result struct{ Code string }
	if issued.Code != 200 || json.Unmarshal(issued.Body.Bytes(), &result) != nil {
		t.Fatal(issued.Body)
	}
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for _, username := range []string{"first", "second"} {
		wg.Add(1)
		go func(username string) {
			defer wg.Done()
			body, _ := json.Marshal(map[string]string{"identityType": "MEMBER", "number": "009", "name": "Member", "code": result.Code, "username": username, "password": "password123", "confirmPassword": "password123"})
			codes <- request(router, "POST", "/api/auth/register", body, nil, "application/json").Code
		}(username)
	}
	wg.Wait()
	close(codes)
	successes := 0
	for code := range codes {
		if code == 201 {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful registrations: %d", successes)
	}
	var count int64
	if err := db.Model(&model.Account{}).Where("identity_type = ? AND identity_id = ?", model.MemberRole, member.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("account count: %d %v", count, err)
	}
}

func TestConcurrentHandoverSingleSuccess(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	people := []model.Member{{StudentNo: "01", Name: "Owner", Major: "CS"}, {StudentNo: "02", Name: "One", Major: "CS"}, {StudentNo: "03", Name: "Two", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	for i := 1; i < 3; i++ {
		a := model.Account{Username: fmt.Sprintf("user%d", i), PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &people[i].ID, Enabled: true}
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
	}
	if r := request(router, "POST", "/api/system/handover/bind", []byte(`{"memberId":1,"password":"password123"}`), owner, "application/json"); r.Code != 200 {
		t.Fatalf("bind %s", r.Body)
	}
	owner = signIn(t, router, "admin")
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for _, id := range []int{2, 3} {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			payload, _ := json.Marshal(map[string]any{"accountId": id, "password": "password123", "previousRole": "MEMBER", "confirm": true})
			codes <- request(router, "POST", "/api/system/handover", payload, owner, "application/json").Code
		}(id)
	}
	wg.Wait()
	close(codes)
	success := 0
	for code := range codes {
		if code == 200 {
			success++
		}
	}
	var count int64
	if err := db.Model(&model.Account{}).Where("role = ? AND enabled = 1", model.Admin).Count(&count).Error; err != nil || count != 1 || success != 1 {
		t.Fatalf("admins %d successful handovers %d, error %v", count, success, err)
	}
}
func TestMemberAndTeacherProjectScope(t *testing.T) {
	db, router := setup(t)
	members := []model.Member{
		{StudentNo: "001", Name: "One", Major: "CS", Skills: "self-skill", Notes: "private-one"},
		{StudentNo: "002", Name: "Two", Major: "CS", Role: "正式", Goals: []string{"考研"}, Direction: "peer-direction", Skills: "peer-skill", Notes: "private-two"},
	}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	teachers := []model.Teacher{{Name: "Teacher One"}, {Name: "Teacher Two"}}
	if err := db.Create(&teachers).Error; err != nil {
		t.Fatal(err)
	}
	projects := []model.Project{{Name: "First", LeaderID: members[0].ID, Progress: "开发中", Notes: "project-secret"}, {Name: "Second", LeaderID: members[1].ID, Progress: "开发中"}}
	if err := db.Create(&projects).Error; err != nil {
		t.Fatal(err)
	}
	for i := range projects {
		if err := db.Model(&projects[i]).Association("Teachers").Append(&model.TeacherReference{ID: teachers[i].ID}); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &members[0].ID, Enabled: true},
		{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teachers[0].ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"member", "teacher"} {
		cookie := signIn(t, router, name)
		list := request(router, "GET", "/api/projects", nil, cookie, "")
		if list.Code != 200 || !bytes.Contains(list.Body.Bytes(), []byte("First")) || bytes.Contains(list.Body.Bytes(), []byte("Second")) || bytes.Contains(list.Body.Bytes(), []byte("private-one")) {
			t.Fatalf("%s list %d %s", name, list.Code, list.Body)
		}
		for _, path := range []string{"/api/projects/2", "/api/projects/2/related"} {
			if response := request(router, "GET", path, nil, cookie, ""); response.Code != 403 {
				t.Fatalf("%s %s: %d %s", name, path, response.Code, response.Body)
			}
		}
		if response := request(router, "PUT", "/api/projects/2", []byte(`{"name":"changed"}`), cookie, "application/json"); response.Code != 403 {
			t.Fatalf("%s modify: %d %s", name, response.Code, response.Body)
		}
	}
	cookie := signIn(t, router, "member")
	if response := request(router, "GET", "/api/projects/1", nil, cookie, ""); response.Code != 200 || bytes.Contains(response.Body.Bytes(), []byte("project-secret")) {
		t.Fatalf("member detail %d %s", response.Code, response.Body)
	}
	for _, path := range []string{"/api/members", "/api/members/2", "/api/members?field=studentNo&q=002"} {
		response := request(router, "GET", path, nil, cookie, "")
		body := response.Body.Bytes()
		if response.Code != 200 || !bytes.Contains(body, []byte(`"name":"Two"`)) ||
			bytes.Contains(body, []byte("peer-skill")) || bytes.Contains(body, []byte("peer-direction")) ||
			bytes.Contains(body, []byte("考研")) || bytes.Contains(body, []byte("private-two")) {
			t.Fatalf("member directory %s: %d %s", path, response.Code, response.Body)
		}
	}
	for _, path := range []string{"/api/members/1", "/api/profile", "/api/members?q=self-skill", "/api/members?field=skills&q=self-skill"} {
		response := request(router, "GET", path, nil, cookie, "")
		if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte("self-skill")) {
			t.Fatalf("own member data %s: %d %s", path, response.Code, response.Body)
		}
	}
	for _, path := range []string{"/api/members?q=peer-skill", "/api/members?field=direction&q=peer-direction", "/api/members?field=goals&q=" + url.QueryEscape("考研")} {
		response := request(router, "GET", path, nil, cookie, "")
		if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte(`"total":0`)) {
			t.Fatalf("peer private search %s: %d %s", path, response.Code, response.Body)
		}
	}
	if response := request(router, "GET", "/api/members/2/related", nil, cookie, ""); response.Code != 200 || bytes.Contains(response.Body.Bytes(), []byte("Second")) {
		t.Fatalf("peer related scope: %d %s", response.Code, response.Body)
	}
	if response := request(router, "PUT", "/api/members/2", []byte(`{"name":"changed"}`), cookie, "application/json"); response.Code != 403 {
		t.Fatalf("peer member write: %d %s", response.Code, response.Body)
	}
}
func TestPasswordResetRequiresChange(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "004", Name: "Student", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	old := signIn(t, router, "student")
	reset := request(router, "POST", "/api/system/accounts/2/reset-password", nil, admin, "application/json")
	var data struct {
		TemporaryPassword string `json:"temporaryPassword"`
	}
	if reset.Code != 200 || json.Unmarshal(reset.Body.Bytes(), &data) != nil || data.TemporaryPassword == "" {
		t.Fatalf("reset: %d %s", reset.Code, reset.Body)
	}
	if r := request(router, "GET", "/api/dashboard", nil, old, ""); r.Code != 401 {
		t.Fatalf("old session: %d", r.Code)
	}
	credentials, _ := json.Marshal(map[string]string{"username": "student", "password": data.TemporaryPassword})
	login := request(router, "POST", "/api/auth/login", credentials, nil, "application/json")
	if login.Code != 200 || len(login.Result().Cookies()) == 0 {
		t.Fatalf("temporary login %d %s", login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]
	if r := request(router, "GET", "/api/dashboard", nil, cookie, ""); r.Code != 403 || !bytes.Contains(r.Body.Bytes(), []byte("PASSWORD_CHANGE_REQUIRED")) {
		t.Fatalf("must change %d %s", r.Code, r.Body)
	}
	payload, _ := json.Marshal(map[string]string{"currentPassword": data.TemporaryPassword, "password": "new-password123"})
	if r := request(router, "POST", "/api/auth/password", payload, cookie, "application/json"); r.Code != 200 {
		t.Fatalf("change %d %s", r.Code, r.Body)
	}
	if r := request(router, "GET", "/api/dashboard", nil, cookie, ""); r.Code != 401 {
		t.Fatalf("temporary session valid %d", r.Code)
	}
}
func TestRoleChangeAndPersonnelDeactivation(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "005", Name: "Student", Major: "CS", Role: "正式"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	student := signIn(t, router, "student")
	if r := request(router, "POST", "/api/system/accounts/2/promote", nil, admin, "application/json"); r.Code != 200 {
		t.Fatalf("promote: %d %s", r.Code, r.Body)
	}
	if r := request(router, "GET", "/api/dashboard", nil, student, ""); r.Code != 401 {
		t.Fatalf("old token survived promotion: %d", r.Code)
	}
	agent := signIn(t, router, "student")
	if r := request(router, "GET", "/api/system/accounts", nil, agent, ""); r.Code != 403 {
		t.Fatalf("agent managed accounts: %d", r.Code)
	}
	if r := request(router, "POST", "/api/system/accounts/2/demote", nil, admin, "application/json"); r.Code != 200 {
		t.Fatalf("demote: %d %s", r.Code, r.Body)
	}
	if r := request(router, "GET", "/api/dashboard", nil, agent, ""); r.Code != 401 {
		t.Fatalf("old token survived demotion: %d", r.Code)
	}
	student = signIn(t, router, "student")
	body := []byte(`{"studentNo":"005","name":"Student","major":"CS","role":"正式","inactive":true}`)
	if r := request(router, "PUT", "/api/members/1", body, admin, "application/json"); r.Code != 200 {
		t.Fatalf("deactivate: %d %s", r.Code, r.Body)
	}
	if r := request(router, "GET", "/api/dashboard", nil, student, ""); r.Code != 401 {
		t.Fatalf("inactive person session: %d", r.Code)
	}
	if err := db.First(&account, account.ID).Error; err != nil || account.Enabled {
		t.Fatalf("account still enabled: %+v %v", account, err)
	}
}
func TestTeacherCanManageOnlyOwnGuidance(t *testing.T) {
	db, router := setup(t)
	member := model.Member{StudentNo: "012", Name: "Student", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	teachers := []model.Teacher{{Name: "Teacher One"}, {Name: "Teacher Two"}}
	if err := db.Create(&teachers).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	teacher := model.Account{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teachers[0].ID, Enabled: true}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, router, "teacher")
	body := []byte(`{"name":"Guided","leaderId":1,"progress":"开发中","teachers":[{"id":1}]}`)
	if r := request(router, "POST", "/api/projects", body, cookie, "application/json"); r.Code != 200 {
		t.Fatalf("create guided project: %d %s", r.Code, r.Body)
	}
	body = []byte(`{"name":"Remove guide","leaderId":1,"progress":"开发中","teachers":[{"id":2}]}`)
	if r := request(router, "PUT", "/api/projects/1", body, cookie, "application/json"); r.Code != 403 {
		t.Fatalf("remove guidance: %d %s", r.Code, r.Body)
	}
	body = []byte(`{"name":"Unguided","leaderId":1,"progress":"开发中","teachers":[{"id":2}]}`)
	if r := request(router, "POST", "/api/projects", body, cookie, "application/json"); r.Code != 403 {
		t.Fatalf("create unguided: %d %s", r.Code, r.Body)
	}
}
func TestTeacherRegistrationCodeExpiryAndRoleInjection(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	staff := "T-01"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	issue := func() string {
		t.Helper()
		r := request(router, "POST", "/api/registration-codes/TEACHER/1", nil, admin, "")
		var response struct{ Code string }
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &response) != nil || response.Code == "" {
			t.Fatalf("issue %d %s", r.Code, r.Body)
		}
		return response.Code
	}
	code := issue()
	payload := func(number, name, token string, role bool) []byte {
		data := map[string]string{"identityType": "TEACHER", "number": number, "name": name, "code": token, "username": "teacher", "password": "password123", "confirmPassword": "password123"}
		if role {
			data["role"] = "ADMIN"
		}
		body, _ := json.Marshal(data)
		return body
	}
	if r := request(router, "POST", "/api/auth/register", payload(staff, "Wrong", code, false), nil, "application/json"); r.Code == 201 {
		t.Fatal("wrong name accepted")
	}
	if r := request(router, "POST", "/api/auth/register", payload(staff, "Teacher", code, true), nil, "application/json"); r.Code != 400 {
		t.Fatalf("role injection: %d %s", r.Code, r.Body)
	}
	if err := db.Model(&model.RegistrationCode{}).Where("identity_type = ?", model.TeacherRole).Update("expires_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if r := request(router, "POST", "/api/auth/register", payload(staff, "Teacher", code, false), nil, "application/json"); r.Code == 201 {
		t.Fatal("expired code accepted")
	}
	replacement := issue()
	if r := request(router, "POST", "/api/auth/register", payload(staff, "Teacher", code, false), nil, "application/json"); r.Code == 201 {
		t.Fatal("superseded code accepted")
	}
	if r := request(router, "POST", "/api/auth/register", payload(staff, "Teacher", replacement, false), nil, "application/json"); r.Code != 201 {
		t.Fatalf("registration %d %s", r.Code, r.Body)
	}
	var account model.Account
	if err := db.Where("username = ?", "teacher").Take(&account).Error; err != nil || account.Role != model.TeacherRole {
		t.Fatalf("teacher role %+v %v", account, err)
	}
}
func TestAccountListFiltersAndEligibleTransfer(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	members := []model.Member{{StudentNo: "100", Name: "Alice", Major: "CS"}, {StudentNo: "200", Name: "Bob", Major: "CS", Inactive: true}}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "alice", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &members[0].ID, Enabled: true},
		{Username: "bob", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &members[1].ID, Enabled: false},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	result := request(router, "GET", "/api/system/accounts?eligible=true&name=Alice", nil, admin, "")
	if result.Code != 200 || !bytes.Contains(result.Body.Bytes(), []byte("alice")) || bytes.Contains(result.Body.Bytes(), []byte("bob")) {
		t.Fatalf("eligible: %d %s", result.Code, result.Body)
	}
	result = request(router, "GET", "/api/system/accounts?status=DISABLED", nil, admin, "")
	if result.Code != 200 || !bytes.Contains(result.Body.Bytes(), []byte("bob")) || bytes.Contains(result.Body.Bytes(), []byte("alice")) {
		t.Fatalf("disabled filter: %d %s", result.Code, result.Body)
	}
}
func TestRestoreRejectsInactiveBoundAdministrator(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "007", Name: "Owner", Major: "CS", Inactive: true}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	backup := request(router, "POST", "/api/system/backup", nil, owner, "")
	if backup.Code != 200 {
		t.Fatalf("backup %d %s", backup.Code, backup.Body)
	}
	if err := db.Model(&member).Update("inactive", false).Error; err != nil {
		t.Fatal(err)
	}
	bind := request(router, "POST", "/api/system/handover/bind", []byte(`{"memberId":1,"password":"password123"}`), owner, "application/json")
	if bind.Code != 200 {
		t.Fatalf("bind %d %s", bind.Code, bind.Body)
	}
	owner = signIn(t, router, "admin")
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	file, err := writer.CreateFormFile("file", "backup.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(backup.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = writer.WriteField("password", "password123"); err != nil {
		t.Fatal(err)
	}
	if err = writer.WriteField("confirm", "true"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	response := request(router, "POST", "/api/system/restore", upload.Bytes(), owner, writer.FormDataContentType())
	if response.Code == 200 {
		t.Fatal("restored inactive administrator")
	}
	if err := db.First(&member, member.ID).Error; err != nil || member.Inactive {
		t.Fatalf("current member changed: %+v %v", member, err)
	}
	if response := request(router, "GET", "/api/dashboard", nil, owner, ""); response.Code != 200 {
		t.Fatalf("admin session invalid: %d", response.Code)
	}
}
func TestRestoreRejectsChangedBoundTeacher(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	staff := "T01"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teacher.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	backup := request(router, "POST", "/api/system/backup", nil, owner, "")
	if backup.Code != 200 {
		t.Fatalf("backup %d %s", backup.Code, backup.Body)
	}
	if err := db.Model(&teacher).Update("name", "Renamed").Error; err != nil {
		t.Fatal(err)
	}
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	file, err := writer.CreateFormFile("file", "backup.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(backup.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = writer.WriteField("password", "password123"); err != nil {
		t.Fatal(err)
	}
	if err = writer.WriteField("confirm", "true"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	response := request(router, "POST", "/api/system/restore", upload.Bytes(), owner, writer.FormDataContentType())
	if response.Code == 200 {
		t.Fatal("restored conflicting teacher")
	}
	if err := db.First(&teacher, teacher.ID).Error; err != nil || teacher.Name != "Renamed" {
		t.Fatalf("teacher changed: %+v %v", teacher, err)
	}
}
func TestDuplicateUsernameDoesNotConsumeCode(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "501", Name: "Student", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	issued := request(router, "POST", "/api/registration-codes/MEMBER/1", nil, admin, "")
	var response struct{ Code string }
	if issued.Code != 200 || json.Unmarshal(issued.Body.Bytes(), &response) != nil {
		t.Fatal(issued.Body)
	}
	body := func(username string) []byte {
		data, _ := json.Marshal(map[string]string{"identityType": "MEMBER", "number": "501", "name": "Student", "code": response.Code, "username": username, "password": "password123", "confirmPassword": "password123"})
		return data
	}
	if r := request(router, "POST", "/api/auth/register", body("admin"), nil, "application/json"); r.Code != 409 {
		t.Fatalf("duplicate username: %d %s", r.Code, r.Body)
	}
	if r := request(router, "POST", "/api/auth/register", body("new-user"), nil, "application/json"); r.Code != 201 {
		t.Fatalf("retry after conflict: %d %s", r.Code, r.Body)
	}
}
func TestRegistrationCodeBoundRevokedAndInactive(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	people := []model.Member{{StudentNo: "101", Name: "One", Major: "CS"}, {StudentNo: "102", Name: "Two", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	issue := func() string {
		t.Helper()
		r := request(router, "POST", "/api/registration-codes/MEMBER/1", nil, admin, "")
		var response struct{ Code string }
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &response) != nil {
			t.Fatalf("issue: %d %s", r.Code, r.Body)
		}
		return response.Code
	}
	register := func(number, name, code, username string) int {
		body, _ := json.Marshal(map[string]string{"identityType": "MEMBER", "number": number, "name": name, "code": code, "username": username, "password": "password123", "confirmPassword": "password123"})
		return request(router, "POST", "/api/auth/register", body, nil, "application/json").Code
	}
	code := issue()
	if status := register("102", "Two", code, "other"); status == 201 {
		t.Fatal("code used for another person")
	}
	if r := request(router, "DELETE", "/api/registration-codes/MEMBER/1", nil, admin, ""); r.Code != 200 {
		t.Fatalf("revoke %d %s", r.Code, r.Body)
	}
	if status := register("101", "One", code, "first"); status == 201 {
		t.Fatal("revoked code accepted")
	}
	code = issue()
	if err := db.Model(&people[0]).Update("inactive", true).Error; err != nil {
		t.Fatal(err)
	}
	if status := register("101", "One", code, "first"); status == 201 {
		t.Fatal("inactive member registered")
	}
	var count int64
	if err := db.Model(&model.Account{}).Where("identity_type = ? AND identity_id = ?", model.MemberRole, people[0].ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("account count %d %v", count, err)
	}
}
func TestRoleEndpointMatrix(t *testing.T) {
	db, router := setup(t)
	members := []model.Member{{StudentNo: "201", Name: "Agent", Major: "CS"}, {StudentNo: "202", Name: "Member", Major: "CS"}}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	staff := "T201"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "agent", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &members[0].ID, Enabled: true},
		{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teacher.ID, Enabled: true},
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &members[1].ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path     string
		expected map[string]int
	}{
		{"/api/dashboard", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 200}},
		{"/api/members", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 200}},
		{"/api/teachers", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 200}},
		{"/api/assets/export", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 403}},
		{"/api/members/export", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 403}},
		{"/api/members/export/fields", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 403}},
		{"/api/competitions/export", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 403}},
		{"/api/projects/export", map[string]int{"admin": 200, "agent": 200, "teacher": 200, "member": 403}},
		{"/api/system/accounts", map[string]int{"admin": 200, "agent": 403, "teacher": 403, "member": 403}},
		{"/api/system/audit", map[string]int{"admin": 200, "agent": 403, "teacher": 403, "member": 403}},
		{"/api/registration-codes?identityType=MEMBER", map[string]int{"admin": 200, "agent": 200, "teacher": 403, "member": 403}},
		{"/api/registration-codes?identityType=TEACHER", map[string]int{"admin": 200, "agent": 403, "teacher": 403, "member": 403}},
	}
	cookies := map[string]*http.Cookie{}
	for _, name := range []string{"admin", "agent", "teacher", "member"} {
		cookies[name] = signIn(t, router, name)
	}
	for _, tc := range cases {
		for name, want := range tc.expected {
			r := request(router, "GET", tc.path, nil, cookies[name], "")
			if r.Code != want {
				t.Errorf("%s %s: got %d want %d: %s", name, tc.path, r.Code, want, r.Body)
			}
		}
	}
	for _, tc := range []struct {
		role, method, path, body string
		status                   int
	}{
		{"teacher", "POST", "/api/members", `{"studentNo":"203","name":"教师新增成员","major":"工学","role":"正式"}`, 200},
		{"teacher", "POST", "/api/assets", `{"name":"教师新增资产","quantity":2}`, 200},
		{"member", "POST", "/api/assets", `{"name":"成员新增资产","quantity":3}`, 200},
		{"member", "POST", "/api/assets", `{"name":"无效数量","quantity":-1}`, 400},
		{"member", "POST", "/api/members", `{"studentNo":"204","name":"普通成员新增成员","major":"工学","role":"正式"}`, 403},
		{"teacher", "PUT", "/api/members/3", `{"name":"尝试编辑"}`, 403},
		{"teacher", "DELETE", "/api/members/3", "", 403},
		{"teacher", "PUT", "/api/assets/1", `{"name":"尝试编辑"}`, 403},
		{"teacher", "DELETE", "/api/assets/1", "", 403},
		{"member", "PUT", "/api/assets/2", `{"name":"尝试编辑"}`, 403},
		{"member", "DELETE", "/api/assets/2", "", 403},
	} {
		r := request(router, tc.method, tc.path, []byte(tc.body), cookies[tc.role], "application/json")
		if r.Code != tc.status {
			t.Errorf("%s %s %s: got %d want %d: %s", tc.role, tc.method, tc.path, r.Code, tc.status, r.Body)
		}
	}
	var assets []model.Asset
	if err := db.Order("id").Find(&assets).Error; err != nil || len(assets) != 2 ||
		assets[0].Name != "教师新增资产" || assets[1].Name != "成员新增资产" {
		t.Fatalf("created assets: %+v %v", assets, err)
	}
}
func TestTeacherExcelScopeAndRollback(t *testing.T) {
	db, router := setup(t)
	member := model.Member{StudentNo: "601", Name: "Student", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	teachers := []model.Teacher{{Name: "Teacher A"}, {Name: "Teacher B"}}
	if err := db.Create(&teachers).Error; err != nil {
		t.Fatal(err)
	}
	projects := []model.Project{{Name: "Own project", LeaderID: member.ID, Progress: "开发中"}, {Name: "Other project", LeaderID: member.ID, Progress: "开发中"}}
	if err := db.Create(&projects).Error; err != nil {
		t.Fatal(err)
	}
	for i := range projects {
		if err := db.Model(&projects[i]).Association("Teachers").Append(&model.TeacherReference{ID: teachers[i].ID}); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teachers[0].ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, router, "teacher")
	exported := request(router, "GET", "/api/projects/export", nil, cookie, "")
	if exported.Code != 200 {
		t.Fatalf("export: %d", exported.Code)
	}
	book, err := excelize.OpenReader(bytes.NewReader(exported.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := book.GetRows(book.GetSheetName(0))
	book.Close()
	if err != nil || len(rows) != 2 || rows[1][1] != "Own project" {
		t.Fatalf("export scope: %v %v", rows, err)
	}
	input := []map[string]string{
		{"id": "1", "name": "Updated own", "leaderId": "601", "teachers": "1", "progress": "开发中"},
		{"id": "2", "name": "Changed other", "leaderId": "601", "teachers": "1", "progress": "开发中"},
	}
	payload, contentType := excelPayload(t, "projects", input, "upsert")
	response := request(router, "POST", "/api/projects/import", payload, cookie, contentType)
	if response.Code != 200 || bytes.Contains(response.Body.Bytes(), []byte(`"imported":true`)) {
		t.Fatalf("import %d %s", response.Code, response.Body)
	}
	var reloaded []model.Project
	if err := db.Order("id").Find(&reloaded).Error; err != nil || len(reloaded) != 2 || reloaded[0].Name != "Own project" || reloaded[1].Name != "Other project" {
		t.Fatalf("rollback: %+v %v", reloaded, err)
	}
}
func TestCrossOriginAndCSRFAreRejected(t *testing.T) {
	_, router := setup(t)
	login := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password123"}`))
	login.Header.Set("Origin", "https://untrusted.invalid")
	login.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, login)
	if response.Code != 403 {
		t.Fatalf("cross-origin login: %d", response.Code)
	}
	cookie := signIn(t, router, "admin")
	update := httptest.NewRequest("PUT", "/api/system/settings", bytes.NewBufferString(`{"title":"invalid"}`))
	update.AddCookie(cookie)
	update.Header.Set("Origin", "http://example.com")
	update.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, update)
	if response.Code != 403 {
		t.Fatalf("missing csrf: %d", response.Code)
	}
	update = httptest.NewRequest("PUT", "/api/system/settings", bytes.NewBufferString(`{"title":"invalid"}`))
	update.AddCookie(cookie)
	update.Header.Set("Origin", "https://untrusted.invalid")
	update.Header.Set("X-CSRF-Token", digest("csrf:"+cookie.Value))
	update.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, update)
	if response.Code != 403 {
		t.Fatalf("cross-origin write: %d", response.Code)
	}
}

func TestRegistrationRateLimit(t *testing.T) {
	_, router := setup(t)
	body, _ := json.Marshal(map[string]string{"identityType": "MEMBER", "number": "999", "name": "Unknown", "code": strings.Repeat("a", 32), "username": "student", "password": "password123", "confirmPassword": "password123"})
	for i := 0; i < 5; i++ {
		r := request(router, "POST", "/api/auth/register", body, nil, "application/json")
		if r.Code != 400 {
			t.Fatalf("attempt %d: %d %s", i, r.Code, r.Body)
		}
	}
	r := request(router, "POST", "/api/auth/register", body, nil, "application/json")
	if r.Code != 429 || r.Header().Get("Retry-After") == "" {
		t.Fatalf("limit: %d %s", r.Code, r.Body)
	}
}
func TestDictionaryUpdatesRequireAdministrator(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "811", Name: "Student", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	a := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	student := signIn(t, router, "student")
	payload := []byte(`{"options":[{"value":"就业","label":"求职","order":2},{"value":"考研","label":"升学","order":1},{"value":"比赛","label":"竞赛","order":0},{"value":"其他","label":"其他","order":3}]}`)
	path := "/api/system/dictionary/members.goals"
	if r := request(router, "PUT", path, payload, student, "application/json"); r.Code != 403 {
		t.Fatalf("member update: %d", r.Code)
	}
	if r := request(router, "PUT", path, payload, admin, "application/json"); r.Code != 200 {
		t.Fatalf("admin update: %d %s", r.Code, r.Body)
	}
	if r := request(router, "GET", "/api/dictionary", nil, student, ""); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte("求职")) {
		t.Fatalf("dictionary read: %d %s", r.Code, r.Body)
	}
	invalid := []byte(`{"options":[{"value":"new","label":"new","order":0}]}`)
	if r := request(router, "PUT", path, invalid, admin, "application/json"); r.Code != 400 {
		t.Fatalf("invalid value accepted: %d", r.Code)
	}
}
func TestProfileRejectsIdentityAndRoleChanges(t *testing.T) {
	db, router := setup(t)
	member := model.Member{StudentNo: "911", Name: "Student", Major: "CS", Role: "正式"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, router, "student")
	for _, body := range []string{
		`{"goals":[],"direction":"x","skills":"x","studentNo":"999"}`,
		`{"goals":[],"direction":"x","skills":"x","name":"changed"}`,
		`{"goals":[],"direction":"x","skills":"x","role":"ADMIN"}`,
	} {
		if r := request(router, "PATCH", "/api/profile", []byte(body), cookie, "application/json"); r.Code != 400 {
			t.Fatalf("identity update: %d %s", r.Code, r.Body)
		}
	}
	if r := request(router, "PATCH", "/api/profile", []byte(`{"goals":["比赛"],"direction":"systems","skills":"Go"}`), cookie, "application/json"); r.Code != 200 {
		t.Fatalf("profile update: %d %s", r.Code, r.Body)
	}
	if err := db.First(&member, member.ID).Error; err != nil || member.StudentNo != "911" || member.Name != "Student" || member.Direction != "systems" {
		t.Fatalf("member: %+v %v", member, err)
	}
	if err := db.First(&account, account.ID).Error; err != nil || account.Role != model.MemberRole {
		t.Fatalf("account: %+v %v", account, err)
	}
}
func TestAuditPagination(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	for i := 0; i < 25; i++ {
		if err := db.Create(&model.Audit{Actor: "test", Module: "test", Action: fmt.Sprintf("entry-%02d", i), Result: "success"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	response := request(router, "GET", "/api/system/audit?page=2", nil, admin, "")
	var data struct {
		Items []model.Audit `json:"items"`
		Total int           `json:"total"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &data) != nil || data.Total != 25 || len(data.Items) != 5 || data.Items[0].Action != "entry-04" {
		t.Fatalf("pagination %d %s", response.Code, response.Body)
	}
}
func TestFailedLoginAuditOmitsPassword(t *testing.T) {
	db, router := setup(t)
	response := request(router, "POST", "/api/auth/login", []byte(`{"username":"unknown","password":"secret-failed-password"}`), nil, "application/json")
	if response.Code != 401 {
		t.Fatalf("login: %d", response.Code)
	}
	var entry model.Audit
	if err := db.Where("module = ? AND action = ? AND result = ?", "auth", "login", "failure").Take(&entry).Error; err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(entry)
	if entry.Actor != "unknown" || bytes.Contains(data, []byte("secret-failed-password")) {
		t.Fatalf("unsafe or incomplete audit: %s", data)
	}
}
func TestAnonymousBusinessEndpointsRequireLogin(t *testing.T) {
	_, router := setup(t)
	for _, kind := range service.BusinessModules {
		paths := []struct{ method, path string }{
			{"GET", "/api/" + kind},
			{"GET", "/api/" + kind + "/1"},
			{"GET", "/api/" + kind + "/export"},
			{"GET", "/api/" + kind + "/template"},
			{"POST", "/api/" + kind + "/import/preview"},
			{"POST", "/api/" + kind + "/import"},
			{"POST", "/api/" + kind},
			{"PUT", "/api/" + kind + "/1"},
			{"DELETE", "/api/" + kind + "/1"},
		}
		if kind != "competitions" {
			paths = append(paths, struct{ method, path string }{"GET", "/api/" + kind + "/1/related"})
		}
		for _, test := range paths {
			response := request(router, test.method, test.path, nil, nil, "")
			if response.Code != 401 {
				t.Errorf("%s %s: got %d", test.method, test.path, response.Code)
			}
		}
	}
}
func TestPersonnelIdentityChangeRevokesRegistrationCode(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "901", Name: "Before", Major: "CS", Role: "正式"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	issued := request(router, "POST", "/api/registration-codes/MEMBER/1", nil, owner, "")
	var data struct{ Code string }
	if issued.Code != 200 || json.Unmarshal(issued.Body.Bytes(), &data) != nil || data.Code == "" {
		t.Fatalf("issue %d %s", issued.Code, issued.Body)
	}
	updated := request(router, "PUT", "/api/members/1", []byte(`{"studentNo":"901","name":"After","major":"CS","role":"正式"}`), owner, "application/json")
	if updated.Code != 200 {
		t.Fatalf("update %d %s", updated.Code, updated.Body)
	}
	payload, _ := json.Marshal(map[string]string{"identityType": "MEMBER", "number": "901", "name": "After", "code": data.Code, "username": "student", "password": "password123", "confirmPassword": "password123"})
	if r := request(router, "POST", "/api/auth/register", payload, nil, "application/json"); r.Code == 201 {
		t.Fatal("old code accepted after identity change")
	}
	var code model.RegistrationCode
	if err := db.Where("identity_type = ? AND identity_id = ?", model.MemberRole, member.ID).Take(&code).Error; err != nil || code.RevokedAt == nil {
		t.Fatalf("code not revoked: %+v %v", code, err)
	}
}
func TestFailedPersonnelAuditRollsBackCodeRevocation(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "902", Name: "Before", Major: "CS", Role: "正式"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	issued := request(router, "POST", "/api/registration-codes/MEMBER/1", nil, owner, "")
	if issued.Code != 200 {
		t.Fatalf("issue %d %s", issued.Code, issued.Body)
	}
	if err := db.Exec("CREATE TRIGGER fail_personnel_audit BEFORE INSERT ON audits WHEN NEW.module = 'members' AND NEW.result = 'success' BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	updated := request(router, "PUT", "/api/members/1", []byte(`{"studentNo":"902","name":"After","major":"CS","role":"正式"}`), owner, "application/json")
	if updated.Code == 200 {
		t.Fatal("update succeeded without audit")
	}
	if err := db.First(&member, member.ID).Error; err != nil || member.Name != "Before" {
		t.Fatalf("member update not rolled back %+v %v", member, err)
	}
	var code model.RegistrationCode
	if err := db.Where("identity_type = ? AND identity_id = ?", model.MemberRole, member.ID).Take(&code).Error; err != nil || code.RevokedAt != nil {
		t.Fatalf("code revocation not rolled back %+v %v", code, err)
	}
}
func TestAgentCannotIssueTeacherCodeOrModifySystem(t *testing.T) {
	db, router := setup(t)
	member := model.Member{StudentNo: "701", Name: "Agent", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	staff := "T701"
	if err := db.Create(&model.Teacher{Name: "Teacher", StaffNo: &staff}).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	agent := model.Account{Username: "agent", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, router, "agent")
	for _, test := range []struct {
		method, path string
		body         []byte
	}{
		{"POST", "/api/registration-codes/TEACHER/1", nil},
		{"DELETE", "/api/registration-codes/TEACHER/1", nil},
		{"POST", "/api/system/accounts/1/disable", nil},
		{"POST", "/api/system/accounts/1/promote", nil},
		{"PUT", "/api/system/settings", []byte(`{"title":"Changed"}`)},
		{"POST", "/api/system/handover", []byte(`{"accountId":1,"password":"password123","previousRole":"MEMBER","confirm":true}`)},
	} {
		r := request(router, test.method, test.path, test.body, cookie, "application/json")
		if r.Code != 403 {
			t.Errorf("%s %s: %d %s", test.method, test.path, r.Code, r.Body)
		}
	}
	var count int64
	if err := db.Model(&model.RegistrationCode{}).Where("identity_type = ?", model.TeacherRole).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("teacher code created: %d %v", count, err)
	}
}
func TestCompetitionRecordsRespectMemberAndTeacherScope(t *testing.T) {
	db, router := setup(t)
	members := []model.Member{{StudentNo: "301", Name: "One", Major: "CS"}, {StudentNo: "302", Name: "Two", Major: "CS"}}
	teachers := []model.Teacher{{Name: "Teacher A"}, {Name: "Teacher B"}}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&teachers).Error; err != nil {
		t.Fatal(err)
	}
	records := []model.CompetitionRecord{{Year: 2026, CustomCompetition: "First Event", Status: "进行中", ProjectMode: "无"}, {Year: 2026, CustomCompetition: "Second Event", Status: "进行中", ProjectMode: "无"}}
	if err := db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}
	for i := range records {
		if err := db.Model(&records[i]).Association("Members").Append(&members[i]); err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&records[i]).Association("Teachers").Append(&model.TeacherReference{ID: teachers[i].ID}); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &members[0].ID, Enabled: true},
		{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teachers[0].ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"member", "teacher"} {
		cookie := signIn(t, router, name)
		response := request(router, "GET", "/api/competition-records", nil, cookie, "")
		if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte("First Event")) || bytes.Contains(response.Body.Bytes(), []byte("Second Event")) {
			t.Fatalf("%s list: %d %s", name, response.Code, response.Body)
		}
		if r := request(router, "GET", "/api/competition-records/2", nil, cookie, ""); r.Code != 403 {
			t.Fatalf("%s detail: %d", name, r.Code)
		}
		if r := request(router, "DELETE", "/api/competition-records/2", nil, cookie, ""); r.Code != 403 {
			t.Fatalf("%s delete: %d", name, r.Code)
		}
	}
}
func TestMemberBusinessRoleDoesNotGrantSystemRole(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "801", Name: "Student", Major: "CS", Role: "正式"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"studentNo":"801","name":"Student","major":"CS","role":"负责人"}`)
	if r := request(router, "PUT", "/api/members/1", payload, owner, "application/json"); r.Code != 200 {
		t.Fatalf("business role update: %d %s", r.Code, r.Body)
	}
	if err := db.First(&account, account.ID).Error; err != nil || account.Role != model.MemberRole {
		t.Fatalf("system role changed: %+v %v", account, err)
	}
	student := signIn(t, router, "student")
	if r := request(router, "GET", "/api/system/accounts", nil, student, ""); r.Code != 403 {
		t.Fatalf("member gained admin access: %d", r.Code)
	}
}
func TestSearchInputCannotEscapeMemberScope(t *testing.T) {
	db, router := setup(t)
	members := []model.Member{{StudentNo: "801", Name: "One", Major: "CS"}, {StudentNo: "802", Name: "Other", Major: "CS"}}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &members[0].ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, router, "student")
	query := url.QueryEscape("' OR 1=1 --")
	response := request(router, "GET", "/api/members?field=name&q="+query, nil, cookie, "")
	if response.Code != 200 || bytes.Contains(response.Body.Bytes(), []byte("Other")) {
		t.Fatalf("scope escaped: %d %s", response.Code, response.Body)
	}
}
func TestDeactivationPreservesBusinessHistory(t *testing.T) {
	db, router := setup(t)
	admin := signIn(t, router, "admin")
	member := model.Member{StudentNo: "008", Name: "Student", Major: "CS", Role: "正式"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	project := model.Project{Name: "Project", LeaderID: member.ID, Progress: "开发中"}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	record := model.CompetitionRecord{Year: 2026, CustomCompetition: "Competition", Status: "进行中", ProjectMode: "已有项目", ProjectID: &project.ID}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&record).Association("Members").Append(&member); err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"studentNo":"008","name":"Student","major":"CS","role":"正式","inactive":true}`)
	if r := request(router, "PUT", "/api/members/1", body, admin, "application/json"); r.Code != 200 {
		t.Fatalf("deactivate: %d %s", r.Code, r.Body)
	}
	var saved model.CompetitionRecord
	if err := db.Preload("Members").Preload("Project").First(&saved, record.ID).Error; err != nil || len(saved.Members) != 1 || saved.Members[0].ID != member.ID || saved.Project == nil || saved.Project.ID != project.ID {
		t.Fatalf("history changed: %+v %v", saved, err)
	}
	if err := db.First(&account, account.ID).Error; err != nil || account.Enabled {
		t.Fatalf("account enabled: %+v %v", account, err)
	}
}
func TestHandoverRollsBackWhenAuditFails(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	people := []model.Member{{StudentNo: "401", Name: "Owner", Major: "CS"}, {StudentNo: "402", Name: "Successor", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	successor := model.Account{Username: "successor", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &people[1].ID, Enabled: true}
	if err := db.Create(&successor).Error; err != nil {
		t.Fatal(err)
	}
	if r := request(router, "POST", "/api/system/handover/bind", []byte(`{"memberId":1,"password":"password123"}`), owner, "application/json"); r.Code != 200 {
		t.Fatalf("bind: %d %s", r.Code, r.Body)
	}
	owner = signIn(t, router, "admin")
	if err := db.Exec("CREATE TRIGGER fail_handover_audit BEFORE INSERT ON audits WHEN NEW.action = 'transfer' AND NEW.result = 'success' BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	response := request(router, "POST", "/api/system/handover", []byte(`{"accountId":2,"password":"password123","previousRole":"AGENT","confirm":true}`), owner, "application/json")
	if response.Code == 200 {
		t.Fatal("handover succeeded without audit")
	}
	var accounts []model.Account
	if err := db.Order("id").Find(&accounts).Error; err != nil || len(accounts) != 2 || accounts[0].Role != model.Admin || accounts[1].Role != model.MemberRole {
		t.Fatalf("roles not rolled back: %+v %v", accounts, err)
	}
	if r := request(router, "GET", "/api/dashboard", nil, owner, ""); r.Code != 200 {
		t.Fatalf("session revoked after rollback: %d", r.Code)
	}
}
func TestTeacherProfileAllowsContactButProtectsIdentity(t *testing.T) {
	db, router := setup(t)
	staff := "T900"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff, College: "Engineering"}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teacher.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, router, "teacher")
	invalid := []byte(`{"direction":"AI","email":"teacher@example.test","phone":"123","staffNo":"T901"}`)
	if r := request(router, "PATCH", "/api/profile", invalid, cookie, "application/json"); r.Code != 400 {
		t.Fatalf("identity modification: %d", r.Code)
	}
	valid := []byte(`{"direction":"AI","email":"teacher@example.test","phone":"123"}`)
	if r := request(router, "PATCH", "/api/profile", valid, cookie, "application/json"); r.Code != 200 {
		t.Fatalf("profile update: %d %s", r.Code, r.Body)
	}
	if err := db.First(&teacher, teacher.ID).Error; err != nil || teacher.StaffNo == nil || *teacher.StaffNo != "T900" || teacher.Direction != "AI" || teacher.Email != "teacher@example.test" {
		t.Fatalf("teacher: %+v %v", teacher, err)
	}
}
func TestSecureCookieAndLogout(t *testing.T) {
	db, router := setup(t)
	secure := New(db)
	secure.PublicOrigin = "https://lab.example.test"
	router = secure.Routes(os.DirFS(t.TempDir()))
	login := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password123"}`))
	login.Header.Set("Origin", "https://lab.example.test")
	login.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	router.ServeHTTP(result, login)
	if result.Code != 200 || len(result.Result().Cookies()) == 0 {
		t.Fatalf("login %d %s", result.Code, result.Body)
	}
	cookie := result.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie flags: %+v", cookie)
	}
	logout := httptest.NewRequest("POST", "/api/auth/logout", nil)
	logout.AddCookie(cookie)
	logout.Header.Set("Origin", "https://lab.example.test")
	logout.Header.Set("X-CSRF-Token", digest("csrf:"+cookie.Value))
	result = httptest.NewRecorder()
	router.ServeHTTP(result, logout)
	if result.Code != 200 {
		t.Fatalf("logout %d %s", result.Code, result.Body)
	}
	if r := request(router, "GET", "/api/dashboard", nil, cookie, ""); r.Code != 401 {
		t.Fatalf("session survived logout: %d", r.Code)
	}
}
func TestBoundAdministratorPersonnelCannotBeDisabledOrDeleted(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "A01", Name: "Owner", Major: "CS", Role: "负责人"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	if r := request(router, "POST", "/api/system/handover/bind", []byte(`{"memberId":1,"password":"password123"}`), owner, "application/json"); r.Code != 200 {
		t.Fatalf("bind %d %s", r.Code, r.Body)
	}
	owner = signIn(t, router, "admin")
	body := []byte(`{"studentNo":"A01","name":"Owner","major":"CS","role":"负责人","inactive":true}`)
	if r := request(router, "PUT", "/api/members/1", body, owner, "application/json"); r.Code != 403 {
		t.Fatalf("disabled owner: %d %s", r.Code, r.Body)
	}
	if r := request(router, "DELETE", "/api/members/1", nil, owner, ""); r.Code != 403 {
		t.Fatalf("deleted owner: %d %s", r.Code, r.Body)
	}
	if err := db.First(&member, member.ID).Error; err != nil || member.Inactive {
		t.Fatalf("owner altered: %+v %v", member, err)
	}
	if r := request(router, "GET", "/api/dashboard", nil, owner, ""); r.Code != 200 {
		t.Fatalf("owner session invalid: %d", r.Code)
	}
}
func TestCredentialSecretsAreNotWrittenToAudit(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "555", Name: "Student", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	pending := model.Member{StudentNo: "556", Name: "Pending", Major: "CS"}
	if err := db.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}
	issued := request(router, "POST", "/api/registration-codes/MEMBER/2", nil, owner, "")
	var code struct{ Code string }
	if issued.Code != 200 || json.Unmarshal(issued.Body.Bytes(), &code) != nil || code.Code == "" {
		t.Fatalf("code: %d %s", issued.Code, issued.Body)
	}
	reset := request(router, "POST", "/api/system/accounts/2/reset-password", nil, owner, "")
	var password struct {
		TemporaryPassword string `json:"temporaryPassword"`
	}
	if reset.Code != 200 || json.Unmarshal(reset.Body.Bytes(), &password) != nil || password.TemporaryPassword == "" {
		t.Fatalf("reset: %d %s", reset.Code, reset.Body)
	}
	var entries []model.Audit
	if err := db.Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(entries)
	for _, secret := range []string{code.Code, password.TemporaryPassword, "password123"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("audit contains secret")
		}
	}
}
func TestTeacherDirectoryVisibilityByRole(t *testing.T) {
	db, router := setup(t)
	people := []model.Member{{StudentNo: "701", Name: "Agent", Major: "CS"}, {StudentNo: "702", Name: "Member", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	staff := "T-01"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff, College: "工学院", Title: "副教授",
		Email: "teacher@example.test", Phone: "123456", Notes: "teacher note"}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "agent", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &people[0].ID, Enabled: true},
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &people[1].ID, Enabled: true},
		{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teacher.ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agent", "teacher", "member"} {
		cookie := signIn(t, router, name)
		for _, path := range []string{"/api/teachers", "/api/teachers/1"} {
			r := request(router, "GET", path, nil, cookie, "")
			if r.Code != 200 {
				t.Fatalf("%s %s: %d %s", name, path, r.Code, r.Body)
			}
			for _, value := range []string{staff, teacher.College, teacher.Title, teacher.Email, teacher.Phone} {
				if !bytes.Contains(r.Body.Bytes(), []byte(value)) {
					t.Fatalf("%s %s missing %s: %s", name, path, value, r.Body)
				}
			}
			if name == "member" && bytes.Contains(r.Body.Bytes(), []byte(teacher.Notes)) {
				t.Fatalf("member saw teacher note: %s", r.Body)
			}
		}
	}
}
func TestTeacherSearchRespectsVisibleFields(t *testing.T) {
	db, router := setup(t)
	people := []model.Member{{StudentNo: "801", Name: "Agent", Major: "CS"}, {StudentNo: "802", Name: "Member", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	staff := "T-801"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff, Email: "search-only@example.test", Phone: "123456", Notes: "hidden teacher note"}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "agent", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &people[0].ID, Enabled: true},
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &people[1].ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agent", "member"} {
		cookie := signIn(t, router, name)
		assertQueryPage(t, router, cookie, filterPath("teachers", "q", teacher.Email), 1, teacher.ID)
		assertQueryPage(t, router, cookie, filterPath("teachers", "staffNo", staff, "phone", "3456", "email", "search-only"), 1, teacher.ID)
		assertQueryPage(t, router, cookie, filterPath("teachers", "q", teacher.Notes), 0)
	}
}
func TestDictionaryRejectsDuplicateLabels(t *testing.T) {
	_, router := setup(t)
	owner := signIn(t, router, "admin")
	payload := []byte(`{"options":[{"value":"就业","label":"同名","order":0},{"value":"考研","label":"同名","order":1},{"value":"比赛","label":"竞赛","order":2},{"value":"其他","label":"其他","order":3}]}`)
	response := request(router, "PUT", "/api/system/dictionary/members.goals", payload, owner, "application/json")
	if response.Code != 400 {
		t.Fatalf("duplicate labels accepted: %d %s", response.Code, response.Body)
	}
}
func TestExcelTemplateRolePermissions(t *testing.T) {
	db, router := setup(t)
	people := []model.Member{{StudentNo: "301", Name: "Agent", Major: "CS"}, {StudentNo: "302", Name: "Member", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	staff := "T301"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "agent", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &people[0].ID, Enabled: true},
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &people[1].ID, Enabled: true},
		{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teacher.ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		kind    string
		allowed map[string]bool
	}{
		{"members", map[string]bool{"admin": true, "agent": true}},
		{"teachers", map[string]bool{"admin": true}},
		{"assets", map[string]bool{"admin": true, "agent": true}},
		{"projects", map[string]bool{"admin": true, "agent": true, "teacher": true}},
		{"competition-records", map[string]bool{"admin": true, "agent": true, "teacher": true}},
		{"competitions", map[string]bool{"admin": true, "agent": true, "teacher": true}},
	}
	cookies := map[string]*http.Cookie{}
	for _, name := range []string{"admin", "agent", "teacher", "member"} {
		cookies[name] = signIn(t, router, name)
	}
	for _, test := range cases {
		for name, cookie := range cookies {
			response := request(router, "GET", "/api/"+test.kind+"/template", nil, cookie, "")
			want := 403
			if test.allowed[name] {
				want = 200
			}
			if response.Code != want {
				t.Errorf("%s %s: got %d want %d", name, test.kind, response.Code, want)
			}
			preview := request(router, "POST", "/api/"+test.kind+"/import/preview", nil, cookie, "")
			previewWant := 403
			if test.allowed[name] {
				previewWant = 400
			}
			if preview.Code != previewWant {
				t.Errorf("%s %s preview: got %d want %d", name, test.kind, preview.Code, previewWant)
			}
		}
	}
}
func TestExcelUpdatePreservesInactiveMember(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "901", Name: "Student", Major: "CS", Role: "正式", Inactive: true}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	payload, contentType := excelPayload(t, "members", []map[string]string{{"id": "1", "studentNo": "901", "name": "Student Updated", "major": "CS", "role": "正式"}}, "upsert")
	response := request(router, "POST", "/api/members/import", payload, owner, contentType)
	if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte(`"imported":true`)) {
		t.Fatalf("import %d %s", response.Code, response.Body)
	}
	if err := db.First(&member, member.ID).Error; err != nil || !member.Inactive || member.Name != "Student Updated" {
		t.Fatalf("member status changed: %+v %v", member, err)
	}
}
func TestHandoverRejectsDisabledOrTeacherAccounts(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	members := []model.Member{{StudentNo: "601", Name: "Owner", Major: "CS"}, {StudentNo: "602", Name: "Disabled", Major: "CS"}}
	if err := db.Create(&members).Error; err != nil {
		t.Fatal(err)
	}
	staff := "T601"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "disabled", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &members[1].ID, Enabled: false},
		{Username: "teacher", PasswordHash: string(hash), Role: model.TeacherRole, IdentityType: model.TeacherRole, IdentityID: &teacher.ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	if r := request(router, "POST", "/api/system/handover/bind", []byte(`{"memberId":1,"password":"password123"}`), owner, "application/json"); r.Code != 200 {
		t.Fatalf("bind: %d %s", r.Code, r.Body)
	}
	owner = signIn(t, router, "admin")
	for _, id := range []int{2, 3} {
		payload, _ := json.Marshal(map[string]any{"accountId": id, "password": "password123", "previousRole": "MEMBER", "confirm": true})
		if r := request(router, "POST", "/api/system/handover", payload, owner, "application/json"); r.Code == 200 {
			t.Fatalf("invalid receiver %d accepted", id)
		}
	}
	var count int64
	if err := db.Model(&model.Account{}).Where("role = ? AND enabled = 1", model.Admin).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("admin count %d %v", count, err)
	}
}
func TestCannotEnableAccountWithInactivePersonnel(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "950", Name: "Student", Major: "CS", Role: "正式", Inactive: true}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	account := model.Account{Username: "student", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: false}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	if r := request(router, "POST", "/api/system/accounts/2/enable", nil, owner, "application/json"); r.Code == 200 {
		t.Fatal("enabled account with inactive member")
	}
	if err := db.First(&account, account.ID).Error; err != nil || account.Enabled {
		t.Fatalf("account enabled: %+v %v", account, err)
	}
	body := []byte(`{"studentNo":"950","name":"Student","major":"CS","role":"正式","inactive":false}`)
	if r := request(router, "PUT", "/api/members/1", body, owner, "application/json"); r.Code != 200 {
		t.Fatalf("activate member: %d %s", r.Code, r.Body)
	}
	if r := request(router, "POST", "/api/system/accounts/2/enable", nil, owner, "application/json"); r.Code != 200 {
		t.Fatalf("enable account: %d %s", r.Code, r.Body)
	}
}
func TestRegistrationRollsBackWhenAuditFails(t *testing.T) {
	db, router := setup(t)
	owner := signIn(t, router, "admin")
	member := model.Member{StudentNo: "600", Name: "Student", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	issued := request(router, "POST", "/api/registration-codes/MEMBER/1", nil, owner, "")
	var code struct{ Code string }
	if issued.Code != 200 || json.Unmarshal(issued.Body.Bytes(), &code) != nil {
		t.Fatalf("issue %d %s", issued.Code, issued.Body)
	}
	if err := db.Exec("CREATE TRIGGER fail_registration_audit BEFORE INSERT ON audits WHEN NEW.action = 'register' BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"identityType": "MEMBER", "number": "600", "name": "Student", "code": code.Code, "username": "student", "password": "password123", "confirmPassword": "password123"})
	if r := request(router, "POST", "/api/auth/register", payload, nil, "application/json"); r.Code == 201 {
		t.Fatal("registration succeeded without audit")
	}
	var count int64
	if err := db.Model(&model.Account{}).Where("username = ?", "student").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("account retained %d %v", count, err)
	}
	var stored model.RegistrationCode
	if err := db.Where("identity_type = ? AND identity_id = ?", model.MemberRole, member.ID).Take(&stored).Error; err != nil || stored.UsedAt != nil {
		t.Fatalf("code consumed %+v %v", stored, err)
	}
}
func TestTeacherDirectoryExportPermission(t *testing.T) {
	db, router := setup(t)
	people := []model.Member{{StudentNo: "A01", Name: "Agent", Major: "CS"}, {StudentNo: "M01", Name: "Member", Major: "CS"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	staff := "T01"
	teacher := model.Teacher{Name: "Teacher", StaffNo: &staff, Email: "teacher@example.test"}
	if err := db.Create(&teacher).Error; err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	accounts := []model.Account{
		{Username: "agent", PasswordHash: string(hash), Role: model.Agent, IdentityType: model.MemberRole, IdentityID: &people[0].ID, Enabled: true},
		{Username: "member", PasswordHash: string(hash), Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &people[1].ID, Enabled: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	response := request(router, "GET", "/api/teachers/export", nil, signIn(t, router, "agent"), "")
	if response.Code != 200 {
		t.Fatalf("agent export: %d", response.Code)
	}
	book, err := excelize.OpenReader(bytes.NewReader(response.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := book.GetRows(book.GetSheetName(0))
	book.Close()
	if err != nil || len(rows) != 2 || !strings.Contains(strings.Join(rows[1], "|"), "teacher@example.test") {
		t.Fatalf("teacher export: %v %v", rows, err)
	}
	if r := request(router, "GET", "/api/teachers/export", nil, signIn(t, router, "member"), ""); r.Code != 403 {
		t.Fatalf("member export: %d", r.Code)
	}
}
func TestLastLoginTracksSuccessfulAuthentication(t *testing.T) {
	db, router := setup(t)
	var account model.Account
	if err := db.Where("username = ?", "admin").Take(&account).Error; err != nil {
		t.Fatal(err)
	}
	if account.LastLoginAt != nil {
		t.Fatal("unexpected login time before authentication")
	}
	if r := request(router, "POST", "/api/auth/login", []byte(`{"username":"admin","password":"incorrect"}`), nil, "application/json"); r.Code != 401 {
		t.Fatalf("failed login: %d", r.Code)
	}
	if err := db.First(&account, account.ID).Error; err != nil || account.LastLoginAt != nil {
		t.Fatalf("failed login changed time: %+v %v", account, err)
	}
	cookie := signIn(t, router, "admin")
	if err := db.First(&account, account.ID).Error; err != nil || account.LastLoginAt == nil {
		t.Fatalf("successful login missing time: %+v %v", account, err)
	}
	response := request(router, "GET", "/api/system/accounts?username=admin", nil, cookie, "")
	if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte(`"lastLoginAt":"`)) {
		t.Fatalf("account list missing login time: %d %s", response.Code, response.Body)
	}
}
func TestPersonnelIdentityLengthsMatchRegistration(t *testing.T) {
	_, router := setup(t)
	owner := signIn(t, router, "admin")
	for _, tc := range []struct{ kind, field, value string }{
		{"members", "studentNo", strings.Repeat("a", 129)},
		{"members", "name", strings.Repeat("n", 257)},
		{"teachers", "name", strings.Repeat("n", 257)},
		{"teachers", "staffNo", strings.Repeat("a", 129)},
	} {
		data := map[string]any{"name": "Valid", "studentNo": "S1", "staffNo": "T1", "major": "CS", "role": "正式"}
		data[tc.field] = tc.value
		body, _ := json.Marshal(data)
		response := request(router, "POST", "/api/"+tc.kind, body, owner, "application/json")
		if response.Code != 400 {
			t.Errorf("%s %s accepted: %d %s", tc.kind, tc.field, response.Code, response.Body)
		}
	}
}
func TestInvalidSessionDoesNotClearNewerCookie(t *testing.T) {
	_, router := setup(t)
	cookie := signIn(t, router, "admin")
	if r := request(router, "POST", "/api/auth/logout", nil, cookie, ""); r.Code != 200 {
		t.Fatalf("logout: %d", r.Code)
	}
	stale := request(router, "GET", "/api/profile", nil, cookie, "")
	if stale.Code != 401 {
		t.Fatalf("stale session: %d", stale.Code)
	}
	if header := stale.Header().Values("Set-Cookie"); len(header) != 0 {
		t.Fatalf("stale response modified browser cookie: %v", header)
	}
}
