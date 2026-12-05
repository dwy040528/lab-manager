package service

import (
	"errors"
	"fmt"
	"lab-manager/internal/model"
	"slices"

	"gorm.io/gorm"
)

const (
	Read   = "read"
	Create = "create"
	Manage = "manage"
	Import = "import"
	Export = "export"
)

var BusinessModules = []string{"members", "teachers", "assets", "projects", "competitions", "competition-records", "development-plans"}

func Allowed(role, module, action string) bool {
	if role == model.Admin {
		return true
	}
	switch module {
	case "settings", "dictionary", "dashboard", "profile":
		return action == Read || module == "profile" && action == Manage
	case "registration-codes":
		return role == model.Agent
	case "accounts", "database", "audit", "handover":
		return false
	}
	switch role {
	case model.Agent:
		return module != "teachers" || action == Read || action == Export
	case model.TeacherRole:
		switch module {
		case "projects", "competition-records", "competitions":
			return true
		case "members", "assets":
			return action == Read || action == Export || action == Create
		case "teachers":
			return action == Read
		}
	case model.MemberRole:
		return action == Read || action == Create && (module == "projects" || module == "competition-records" || module == "assets")
	}
	return false
}

func Scope(q *gorm.DB, a model.Account, kind string) *gorm.DB {
	if a.Role == model.Admin || a.Role == model.Agent {
		return q
	}
	if a.IdentityID == nil || !Allowed(a.Role, kind, Read) {
		return q.Where("1 = 0")
	}
	id := *a.IdentityID
	if a.Role == model.MemberRole {
		switch kind {
		case "projects":
			return q.Where("(projects.leader_id = ? OR EXISTS (SELECT 1 FROM project_members pm WHERE pm.project_id = projects.id AND pm.member_id = ?))", id, id)
		case "competition-records":
			return q.Where("EXISTS (SELECT 1 FROM competition_record_members rm WHERE rm.competition_record_id = competition_records.id AND rm.member_id = ?)", id)
		case "development-plans":
			return q.Where("development_plans.member_id = ?", id)
		}
	}
	if a.Role == model.TeacherRole {
		switch kind {
		case "projects":
			return q.Where("EXISTS (SELECT 1 FROM project_teachers pt WHERE pt.project_id = projects.id AND pt.teacher_id = ?)", id)
		case "competition-records":
			return q.Where("EXISTS (SELECT 1 FROM competition_record_teachers rt WHERE rt.competition_record_id = competition_records.id AND rt.teacher_id = ?)", id)
		}
	}
	return q
}

func CheckScope(db *gorm.DB, a model.Account, kind string, id uint) error {
	if id == 0 {
		return gorm.ErrRecordNotFound
	}
	err := Scope(db, a, kind).Select("id").Take(NewEntity(kind), id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) && (a.Role == model.TeacherRole || a.Role == model.MemberRole) {
		return ErrForbidden
	}
	return err
}

func PreloadVisible(q *gorm.DB, a model.Account, kind string) *gorm.DB {
	scopeProject := func(tx *gorm.DB) *gorm.DB { return Scope(tx, a, "projects") }
	switch kind {
	case "competition-records":
		return q.Preload("Teachers").Preload("Competition").Preload("Members").Preload("Project", scopeProject)
	case "development-plans":
		return q.Preload("Member").Preload("Projects", scopeProject).Preload("Competitions")
	default:
		return Preload(q, kind)
	}
}

// SaveAs applies the same ownership and personnel rules to forms and workbook rows.
func (s Service) SaveAs(tx *gorm.DB, a model.Account, kind string, entity any, id uint) error {
	if a.Role == model.MemberRole {
		if id != 0 || a.IdentityID == nil || a.IdentityType != model.MemberRole || !Allowed(a.Role, kind, Create) {
			return ErrForbidden
		}
		if err := prepareMemberCreation(tx, a, entity); err != nil {
			return err
		}
	}
	if id != 0 {
		if err := CheckScope(tx, a, kind, id); err != nil {
			return err
		}
	}
	if a.Role == model.TeacherRole {
		var teachers []model.TeacherReference
		switch x := entity.(type) {
		case *model.Project:
			teachers = x.Teachers
		case *model.CompetitionRecord:
			teachers = x.Teachers
			if x.ProjectID != nil {
				if err := CheckScope(tx, a, "projects", *x.ProjectID); err != nil {
					if id == 0 || !errors.Is(err, ErrForbidden) {
						return err
					}
					var previous model.CompetitionRecord
					if err := tx.Select("project_id").Take(&previous, id).Error; err != nil {
						return err
					}
					if previous.ProjectID == nil || *previous.ProjectID != *x.ProjectID {
						return ErrForbidden
					}
				}
			}
		}
		if kind == "projects" || kind == "competition-records" {
			var self bool
			if a.IdentityID != nil {
				for _, teacher := range teachers {
					self = self || teacher.ID == *a.IdentityID
				}
			}
			if !self {
				return ErrForbidden
			}
		}
	}
	var identityType string
	switch kind {
	case "members":
		identityType = model.MemberRole
	case "teachers":
		identityType = model.TeacherRole
	}
	var before Identity
	if identityType != "" && id != 0 {
		var err error
		before, err = LookupIdentity(tx, identityType, id)
		if err != nil {
			return err
		}
	}
	if teacher, ok := entity.(*model.Teacher); ok && teacher.StaffNo == nil && (id == 0 || before.Number != "") {
		return errors.New("新建教师必须填写工号，已有工号须保留有效值")
	}
	if err := s.Save(tx, entity, id); err != nil {
		return err
	}
	if identityType != "" && id != 0 {
		after, err := LookupIdentity(tx, identityType, id)
		if err != nil {
			return err
		}
		return UpdateIdentityAccess(tx, a, identityType, before, after)
	}
	return nil
}

func prepareMemberCreation(tx *gorm.DB, a model.Account, entity any) error {
	self := *a.IdentityID
	var members []model.Member
	switch record := entity.(type) {
	case *model.Asset:
		record.Base = model.Base{}
	case *model.Project:
		if record.LeaderID != self {
			return fmt.Errorf("成员新增项目时，项目负责人须为本人（%w）", ErrForbidden)
		}
		record.Base = model.Base{}
		record.Leader = model.Member{}
		members = record.Members
		for i, competition := range record.Competitions {
			record.Competitions[i] = model.Competition{Base: model.Base{ID: competition.ID}}
		}
	case *model.CompetitionRecord:
		if !slices.ContainsFunc(record.Members, func(member model.Member) bool { return member.ID == self }) {
			return fmt.Errorf("成员新增参赛记录时，参赛成员须包含本人（%w）", ErrForbidden)
		}
		if record.ProjectID != nil {
			if err := CheckScope(tx, a, "projects", *record.ProjectID); err != nil {
				return err
			}
		}
		record.Base = model.Base{}
		record.Project = nil
		record.Competition = nil
		members = record.Members
	default:
		return ErrForbidden
	}
	// Creation links to existing records by ID. Nested payloads must not replace them.
	for i, member := range members {
		members[i] = model.Member{Base: model.Base{ID: member.ID}}
	}
	return nil
}

func (s Service) DeleteAs(tx *gorm.DB, a model.Account, kind string, id uint) error {
	if err := CheckScope(tx, a, kind, id); err != nil {
		return err
	}
	identityType := map[string]string{"members": model.MemberRole, "teachers": model.TeacherRole}[kind]
	if identityType != "" {
		var linked model.Account
		err := tx.Where("identity_type = ? AND identity_id = ?", identityType, id).Take(&linked).Error
		switch {
		case err == nil && linked.Role == model.Admin:
			return ErrProtectedAdmin
		case err == nil:
			return ErrBound
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
		if err := RevokeCode(tx, identityType, id); err != nil {
			return err
		}
	}
	return (Service{DB: tx}).Delete(kind, id)
}
