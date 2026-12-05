package handler

import (
	"lab-manager/internal/model"
	"lab-manager/internal/service"
	"reflect"

	"github.com/gin-gonic/gin"
)

type permission struct{ module, action string }

func currentPermission(c *gin.Context, a model.Account) error {
	if value, ok := c.Get("permission"); ok {
		p := value.(permission)
		if a.MustChangePassword {
			return errPasswordRequired
		}
		if !service.Allowed(a.Role, p.module, p.action) {
			return service.ErrForbidden
		}
	}
	return nil
}

func require(module, action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("permission", permission{module, action})
		if err := currentPermission(c, actor(c)); err != nil {
			securityError(c, err)
			c.Abort()
			return
		}
		c.Next()
	}
}

func sessionData(a model.Account, name, csrf string) gin.H {
	caps := map[string]map[string]bool{}
	modules := append(append([]string{}, service.BusinessModules...), "dashboard", "accounts", "registration-codes", "handover")
	if !a.MustChangePassword {
		for _, m := range modules {
			caps[m] = map[string]bool{}
			for _, action := range []string{service.Read, service.Create, service.Update, service.Manage, service.Import, service.Export} {
				caps[m][action] = service.Allowed(a.Role, m, action)
			}
		}
	}
	return gin.H{
		"authenticated": true, "id": a.ID, "username": a.Username, "realName": name,
		"identityType": a.IdentityType, "identityId": a.IdentityID, "role": a.Role,
		"mustChangePassword": a.MustChangePassword, "csrfToken": csrf, "capabilities": caps,
	}
}

func memberSummary(m model.Member) gin.H { return gin.H{"id": m.ID, "name": m.Name} }

func projectSummary(p model.Project) gin.H {
	return gin.H{"id": p.ID, "name": p.Name, "progress": p.Progress}
}

// visibleRecord is also used for related results, including the nested records
// that would otherwise inherit private fields from GORM preloads.
func visibleRecord(a model.Account, record any) any {
	member := a.Role == model.MemberRole
	switch x := record.(type) {
	case model.Member:
		if member || a.Role == model.TeacherRole {
			fields := gin.H{"id": x.ID, "name": x.Name, "studentNo": x.StudentNo, "major": x.Major, "role": x.Role, "customRole": x.CustomRole, "inactive": x.Inactive}
			if member && a.IdentityID != nil && *a.IdentityID == x.ID {
				fields["goals"], fields["direction"], fields["skills"] = x.Goals, x.Direction, x.Skills
			}
			return fields
		}
	case model.Teacher:
		if member {
			return gin.H{"id": x.ID, "name": x.Name, "staffNo": x.StaffNo, "college": x.College,
				"title": x.Title, "email": x.Email, "phone": x.Phone, "direction": x.Direction}
		}
	case model.Asset:
		if member {
			return gin.H{"id": x.ID, "name": x.Name, "model": x.Model, "quantity": x.Quantity}
		}
	case model.Project:
		if member {
			people := make([]gin.H, 0, len(x.Members))
			for _, m := range x.Members {
				people = append(people, memberSummary(m))
			}
			return gin.H{"id": x.ID, "name": x.Name, "progress": x.Progress, "leader": memberSummary(x.Leader), "members": people, "teachers": x.Teachers}
		}
		if a.Role == model.TeacherRole {
			x.Leader.Notes = ""
			for i := range x.Members {
				x.Members[i].Notes = ""
				x.Members[i].Goals = nil
				x.Members[i].Skills, x.Members[i].Direction = "", ""
			}
			x.Leader.Goals = nil
			x.Leader.Skills, x.Leader.Direction = "", ""
			return x
		}
	case model.CompetitionRecord:
		if member {
			people := make([]gin.H, 0, len(x.Members))
			for _, m := range x.Members {
				people = append(people, memberSummary(m))
			}
			return gin.H{"id": x.ID, "year": x.Year, "status": x.Status, "result": x.Result, "competitionId": x.CompetitionID, "competition": x.Competition, "customCompetition": x.CustomCompetition, "members": people, "teachers": x.Teachers}
		}
		if a.Role == model.TeacherRole {
			for i := range x.Members {
				x.Members[i].Notes, x.Members[i].Skills, x.Members[i].Direction = "", "", ""
				x.Members[i].Goals = nil
			}
			if x.Project != nil {
				project := visibleRecord(a, *x.Project).(model.Project)
				x.Project = &project
			}
			return x
		}
	case model.DevelopmentPlan:
		if member {
			projects := make([]gin.H, 0, len(x.Projects))
			for _, p := range x.Projects {
				projects = append(projects, projectSummary(p))
			}
			return gin.H{"id": x.ID, "memberId": x.MemberID, "member": memberSummary(x.Member), "projects": projects, "competitions": x.Competitions, "notes": x.Notes}
		}
	}
	return record
}

func visibleList(a model.Account, records any) []any {
	rows := reflect.Indirect(reflect.ValueOf(records))
	out := make([]any, 0, rows.Len())
	for i := 0; i < rows.Len(); i++ {
		out = append(out, visibleRecord(a, rows.Index(i).Interface()))
	}
	return out
}
