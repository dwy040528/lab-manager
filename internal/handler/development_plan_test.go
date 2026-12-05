package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

func TestOwnDevelopmentPlan(t *testing.T) {
	db, router := setup(t)
	people := []model.Member{{StudentNo: "001", Name: "本人"}, {StudentNo: "002", Name: "其他成员"}}
	if err := db.Create(&people).Error; err != nil {
		t.Fatal(err)
	}
	self, peer := people[0].ID, people[1].ID
	projects := []model.Project{{Name: "本人项目", LeaderID: self}, {Name: "未开放项目", LeaderID: peer}}
	if err := db.Create(&projects).Error; err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	account := model.Account{Username: "member", PasswordHash: string(hash), Role: model.MemberRole,
		IdentityType: model.MemberRole, IdentityID: &self, Enabled: true}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	admin, member := signIn(t, router, "admin"), signIn(t, router, "member")
	const endpoint = "/api/development-plans"
	call := func(cookie *http.Cookie, method, path string, data any, status int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		response := request(router, method, path, body, cookie, "application/json")
		if response.Code != status {
			t.Fatalf("%s %s: %d %s, want %d", method, path, response.Code, response.Body, status)
		}
		return response
	}

	var state struct {
		Capabilities map[string]map[string]bool
	}
	if err := json.Unmarshal(call(member, "GET", "/api/auth/session", nil, 200).Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	caps := state.Capabilities["development-plans"]
	if !caps[service.Create] || !caps[service.Update] || caps[service.Manage] {
		t.Fatalf("member development plan capabilities: %v", caps)
	}

	call(admin, "POST", endpoint, map[string]any{"memberId": peer}, 200)
	call(member, "POST", endpoint, map[string]any{"memberId": peer}, 403)
	call(member, "POST", endpoint, map[string]any{
		"memberId": self, "projects": []map[string]uint{{"id": projects[1].ID}},
	}, 403)
	call(member, "POST", endpoint, map[string]any{"memberId": self, "member": map[string]uint{"id": peer}}, 200)

	var own, other model.DevelopmentPlan
	if err := db.Take(&own, "member_id = ?", self).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Take(&other, "member_id = ?", peer).Error; err != nil {
		t.Fatal(err)
	}
	ownPath := fmt.Sprintf("%s/%d", endpoint, own.ID)
	otherPath := fmt.Sprintf("%s/%d", endpoint, other.ID)
	assertQueryPage(t, router, member, endpoint, 1, own.ID)
	call(member, "GET", otherPath, nil, 403)
	call(member, "PUT", otherPath, map[string]any{"memberId": self}, 403)
	call(member, "PUT", ownPath, map[string]any{"memberId": peer, "notes": "转给其他成员"}, 403)
	call(member, "PUT", ownPath, map[string]any{
		"memberId": self, "notes": "尝试不可见项目", "projects": []map[string]uint{{"id": projects[1].ID}},
	}, 403)

	call(member, "PUT", ownPath, map[string]any{
		"memberId": self, "notes": "学习嵌入式", "projects": []map[string]uint{{"id": projects[0].ID}},
	}, 200)
	response := call(member, "GET", ownPath, nil, 200)
	if !bytes.Contains(response.Body.Bytes(), []byte("学习嵌入式")) || !bytes.Contains(response.Body.Bytes(), []byte("本人项目")) {
		t.Fatalf("plan detail: %s", response.Body)
	}
	if err := db.Model(&own).Association("Projects").Append(&projects[1]); err != nil {
		t.Fatal(err)
	}
	call(member, "PUT", ownPath, map[string]any{"memberId": self, "notes": "", "projects": []any{}}, 200)
	response = call(member, "GET", ownPath, nil, 200)
	if !bytes.Contains(response.Body.Bytes(), []byte(`"notes":""`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"projects":[]`)) {
		t.Fatalf("cleared plan detail: %s", response.Body)
	}
	var saved model.DevelopmentPlan
	if err := db.Preload("Projects").Take(&saved, own.ID).Error; err != nil || saved.MemberID != self || saved.Notes != "" ||
		len(saved.Projects) != 1 || saved.Projects[0].ID != projects[1].ID {
		t.Fatalf("preserving the unlisted project when saving: %+v %v", saved, err)
	}
	call(member, "DELETE", ownPath, nil, 403)
	call(member, "POST", endpoint, map[string]uint{"memberId": self}, 400)
}
