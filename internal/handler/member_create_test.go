package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

func TestMemberCreateProjectAndCompetitionRecord(t *testing.T) {
	db, router := setup(t)
	people := []model.Member{{StudentNo: "001", Name: "本人"}, {StudentNo: "002", Name: "其他成员"}}
	teachers := []model.Teacher{{Name: "指导老师一"}, {Name: "指导老师二"}}
	competitions := []model.Competition{{Name: "库内竞赛"}}
	for _, rows := range []any{&people, &teachers, &competitions} {
		if err := db.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	self, peer := people[0].ID, people[1].ID
	hidden := model.Project{Name: "其他成员项目", LeaderID: peer}
	if err := db.Create(&hidden).Error; err != nil {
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
	member := signIn(t, router, "member")
	session := request(router, "GET", "/api/auth/session", nil, member, "")
	var state struct{ Capabilities map[string]map[string]bool }
	if err := json.Unmarshal(session.Body.Bytes(), &state); err != nil || session.Code != 200 {
		t.Fatalf("session: %d %s", session.Code, session.Body)
	}
	for _, module := range []string{"projects", "competition-records", "assets"} {
		if p := state.Capabilities[module]; !p[service.Create] || p[service.Manage] || p[service.Import] {
			t.Fatalf("member capabilities for %s: %v", module, p)
		}
	}

	call := func(method, path string, data any, want int) {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		response := request(router, method, "/api/"+path, body, member, "application/json")
		if response.Code != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, response.Code, response.Body, want)
		}
	}
	call(http.MethodPost, "members", map[string]any{"name": "其他成员"}, 403)
	project := map[string]any{
		"name": "成员新建项目", "leaderId": peer, "progress": "开发中",
		"members":      []map[string]any{{"id": peer, "name": "不应写入"}},
		"teachers":     []map[string]any{{"id": teachers[1].ID}},
		"competitions": []map[string]any{{"id": competitions[0].ID}},
	}
	call(http.MethodPost, "projects", project, 403)
	project["leaderId"] = self
	project["leader"] = map[string]uint{"id": peer}
	call(http.MethodPost, "projects", project, 200)
	var saved model.Project
	if err := service.Preload(db, "projects").Take(&saved, "name = ?", "成员新建项目").Error; err != nil {
		t.Fatal(err)
	}
	if saved.LeaderID != self || len(saved.Members) != 1 || saved.Members[0].ID != peer || saved.Members[0].Name != "其他成员" ||
		len(saved.Teachers) != 1 || saved.Teachers[0].ID != teachers[1].ID || len(saved.Competitions) != 1 {
		t.Fatalf("created project: %+v", saved)
	}

	record := map[string]any{
		"year": 2026, "status": "进行中", "projectMode": "已有项目", "projectId": saved.ID,
		"competitionId": competitions[0].ID, "members": []map[string]uint{{"id": peer}},
		"teachers": []map[string]uint{{"id": teachers[0].ID}, {"id": teachers[1].ID}},
	}
	call(http.MethodPost, "competition-records", record, 403)
	delete(record, "members")
	call(http.MethodPost, "competition-records", record, 403)
	record["members"] = []map[string]uint{{"id": self}, {"id": peer}}
	record["projectId"] = hidden.ID
	call(http.MethodPost, "competition-records", record, 403)
	record["projectId"] = saved.ID
	record["project"] = map[string]uint{"id": hidden.ID}
	call(http.MethodPost, "competition-records", record, 200)
	var participation model.CompetitionRecord
	if err := service.Preload(db, "competition-records").Take(&participation).Error; err != nil {
		t.Fatal(err)
	}
	if participation.ProjectID == nil || *participation.ProjectID != saved.ID || len(participation.Members) != 2 || len(participation.Teachers) != 2 {
		t.Fatalf("created participation: %+v", participation)
	}

	for _, row := range []struct {
		path, name string
	}{
		{"projects/" + fmt.Sprint(saved.ID), "成员新建项目"},
		{"competition-records/" + fmt.Sprint(participation.ID), "库内竞赛"},
	} {
		response := request(router, "GET", "/api/"+row.path, nil, member, "")
		if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte(row.name)) {
			t.Fatalf("member read %s: %d %s", row.path, response.Code, response.Body)
		}
		call(http.MethodPut, row.path, map[string]any{}, 403)
		call(http.MethodDelete, row.path, nil, 403)
	}
}
