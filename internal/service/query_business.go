package service

import (
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"lab-manager/internal/model"
)

type MemberQuery struct {
	Name       string   `form:"name" binding:"max=160"`
	StudentNo  string   `form:"studentNo" binding:"max=128"`
	Major      string   `form:"major" binding:"max=160"`
	Roles      []string `form:"roles" binding:"max=50,dive,required,max=64"`
	Goals      []string `form:"goals" binding:"max=50,dive,required,max=64"`
	Direction  string   `form:"direction" binding:"max=160"`
	Skills     string   `form:"skills" binding:"max=160"`
	Inactive   *bool    `form:"inactive"`
	ProjectIDs []uint   `form:"projectIds" binding:"max=50,dive,gt=0"`
}

func (f MemberQuery) Filter(db, q *gorm.DB, a model.Account) (*gorm.DB, error) {
	if len(f.Goals) > 0 || strings.TrimSpace(f.Direction) != "" || strings.TrimSpace(f.Skills) != "" {
		if a.Role == model.TeacherRole {
			return nil, ErrForbidden
		}
		if a.Role == model.MemberRole {
			q = q.Where("members.id = ?", a.IdentityID)
		}
	}
	q = QueryText(q, "members.name", f.Name)
	q = QueryText(q, "members.student_no", f.StudentNo)
	q = QueryText(q, "members.major", f.Major)
	q = QuerySet(q, "members.role IN ?", f.Roles)
	q = queryJSONValues(q, "members.goals", f.Goals)
	q = QueryText(q, "members.direction", f.Direction)
	q = QueryText(q, "members.skills", f.Skills)
	q = QueryBool(q, "members.inactive = ?", f.Inactive)
	if len(f.ProjectIDs) > 0 {
		projects := Scope(db.Model(&model.Project{}).Where("projects.id IN ?", f.ProjectIDs), a, "projects")
		q = q.Where("(members.id IN (?) OR members.id IN (SELECT member_id FROM project_members WHERE project_id IN (?)))",
			projects.Session(&gorm.Session{}).Select("projects.leader_id"), projects.Select("projects.id"))
	}
	return q, nil
}

type AssetQuery struct {
	Name        string `form:"name" binding:"max=160"`
	Model       string `form:"model" binding:"max=160"`
	Usage       string `form:"usage" binding:"max=160"`
	MinQuantity *int   `form:"minQuantity" binding:"omitempty,min=0"`
	MaxQuantity *int   `form:"maxQuantity" binding:"omitempty,min=0"`
	StockFrom   string `form:"stockFrom" binding:"max=10"`
	StockTo     string `form:"stockTo" binding:"max=10"`
}

func (f AssetQuery) Filter(_ *gorm.DB, q *gorm.DB, a model.Account) (*gorm.DB, error) {
	if a.Role == model.MemberRole && (f.Usage != "" || f.StockFrom != "" || f.StockTo != "") {
		return nil, ErrForbidden
	}
	q = QueryText(q, "assets.name", f.Name)
	q = QueryText(q, "assets.model", f.Model)
	q = QueryText(q, "assets.usage", f.Usage)
	q, err := QueryNumber(q, "assets.quantity", f.MinQuantity, f.MaxQuantity)
	if err != nil {
		return nil, err
	}
	return QueryDates(q, "assets.stock_date", f.StockFrom, f.StockTo, false)
}

type ProjectQuery struct {
	Name           string   `form:"name" binding:"max=160"`
	Progress       []string `form:"progressValues" binding:"max=50,dive,required,max=64"`
	Natures        []string `form:"natures" binding:"max=50,dive,required,max=64"`
	LeaderIDs      []uint   `form:"leaderIds" binding:"max=50,dive,gt=0"`
	MemberIDs      []uint   `form:"memberIds" binding:"max=50,dive,gt=0"`
	TeacherIDs     []uint   `form:"teacherIds" binding:"max=50,dive,gt=0"`
	CompetitionIDs []uint   `form:"competitionIds" binding:"max=50,dive,gt=0"`
	MemberFirst    uint     `form:"memberFirst" binding:"max=4294967295"`
}

func (f ProjectQuery) Filter(_ *gorm.DB, q *gorm.DB, a model.Account) (*gorm.DB, error) {
	if a.Role == model.MemberRole && (len(f.Natures) > 0 || len(f.CompetitionIDs) > 0) {
		return nil, ErrForbidden
	}
	q = QueryText(q, "projects.name", f.Name)
	q = QuerySet(q, "projects.progress IN ?", f.Progress)
	q = queryJSONValues(q, "projects.natures", f.Natures)
	q = QuerySet(q, "projects.leader_id IN ?", f.LeaderIDs)
	q = QuerySet(q, "projects.id IN (SELECT project_id FROM project_members WHERE member_id IN ?)", f.MemberIDs)
	q = QuerySet(q, "projects.id IN (SELECT project_id FROM project_teachers WHERE teacher_id IN ?)", f.TeacherIDs)
	q = QuerySet(q, "projects.id IN (SELECT project_id FROM project_competitions WHERE competition_id IN ?)", f.CompetitionIDs)
	return q, nil
}

func (f ProjectQuery) PrioritizeMember(q *gorm.DB, a model.Account, paging PageQuery) (*gorm.DB, bool) {
	if f.MemberFirst == 0 || paging.Sort != "" || (a.Role != model.Admin && a.Role != model.Agent) {
		return q, false
	}
	return q.Clauses(clause.OrderBy{Expression: clause.Expr{
		SQL:  "CASE WHEN projects.leader_id = ? OR projects.id IN (SELECT project_id FROM project_members WHERE member_id = ?) THEN 0 ELSE 1 END, projects.id DESC",
		Vars: []any{f.MemberFirst, f.MemberFirst},
	}}), true
}

type CompetitionQuery struct {
	Name       string   `form:"name" binding:"max=160"`
	Track      string   `form:"track" binding:"max=160"`
	Level      string   `form:"level" binding:"max=160"`
	Catalog    string   `form:"catalog" binding:"max=160"`
	Department string   `form:"department" binding:"max=160"`
	Organizer  string   `form:"organizer" binding:"max=160"`
	MajorModes []string `form:"majorModes" binding:"max=50,dive,required,max=64"`
	Grades     []string `form:"grades" binding:"max=50,dive,required,max=64"`
	Focus      *bool    `form:"focus"`
}

func (f CompetitionQuery) Filter(_ *gorm.DB, q *gorm.DB, _ model.Account) (*gorm.DB, error) {
	q = QueryText(q, "competitions.name", f.Name)
	q = QueryText(q, "competitions.track", f.Track)
	q = QueryText(q, "competitions.level", f.Level)
	q = QueryText(q, "competitions.catalog", f.Catalog)
	q = QueryText(q, "competitions.department", f.Department)
	q = QueryText(q, "competitions.organizer", f.Organizer)
	q = QuerySet(q, "competitions.major_mode IN ?", f.MajorModes)
	q = queryJSONValues(q, "competitions.grades", f.Grades)
	return QueryBool(q, "COALESCE(competitions.focus, 0) = ?", f.Focus), nil
}

type CompetitionRecordQuery struct {
	CompetitionIDs  []uint   `form:"competitionIds" binding:"max=50,dive,gt=0"`
	CompetitionName string   `form:"competitionName" binding:"max=160"`
	Level           string   `form:"level" binding:"max=160"`
	YearFrom        *int     `form:"yearFrom" binding:"omitempty,min=1900,max=9999"`
	YearTo          *int     `form:"yearTo" binding:"omitempty,min=1900,max=9999"`
	Statuses        []string `form:"statuses" binding:"max=50,dive,required,max=64"`
	ProjectModes    []string `form:"projectModes" binding:"max=50,dive,required,max=64"`
	ProjectIDs      []uint   `form:"projectIds" binding:"max=50,dive,gt=0"`
	MemberIDs       []uint   `form:"memberIds" binding:"max=50,dive,gt=0"`
	TeacherIDs      []uint   `form:"teacherIds" binding:"max=50,dive,gt=0"`
	Result          string   `form:"result" binding:"max=160"`
	HasResult       *bool    `form:"hasResult"`
}

func (f CompetitionRecordQuery) Filter(db, q *gorm.DB, a model.Account) (*gorm.DB, error) {
	if a.Role == model.MemberRole && (len(f.ProjectIDs) > 0 || len(f.ProjectModes) > 0) {
		return nil, ErrForbidden
	}
	q = QuerySet(q, "competition_records.competition_id IN ?", f.CompetitionIDs)
	if strings.TrimSpace(f.CompetitionName) != "" {
		term := QueryPattern(f.CompetitionName)
		q = q.Where("(competition_records.custom_competition LIKE ? ESCAPE '!' OR EXISTS (SELECT 1 FROM competitions WHERE competitions.id = competition_records.competition_id AND competitions.name LIKE ? ESCAPE '!'))", term, term)
	}
	if strings.TrimSpace(f.Level) != "" {
		q = q.Where("competition_records.competition_id IN (?)", QueryText(db.Model(&model.Competition{}).Select("id"), "competitions.level", f.Level))
	}
	q = QuerySet(q, "competition_records.status IN ?", f.Statuses)
	q = QuerySet(q, "competition_records.project_mode IN ?", f.ProjectModes)
	if len(f.ProjectIDs) > 0 {
		projects := Scope(db.Model(&model.Project{}).Select("projects.id").Where("projects.id IN ?", f.ProjectIDs), a, "projects")
		q = q.Where("competition_records.project_id IN (?)", projects)
	}
	q = QuerySet(q, "competition_records.id IN (SELECT competition_record_id FROM competition_record_members WHERE member_id IN ?)", f.MemberIDs)
	q = QuerySet(q, "competition_records.id IN (SELECT competition_record_id FROM competition_record_teachers WHERE teacher_id IN ?)", f.TeacherIDs)
	q = QueryText(q, "competition_records.result", f.Result)
	q = QueryBool(q, "(TRIM(COALESCE(competition_records.result,'')) <> '') = ?", f.HasResult)
	return QueryNumber(q, "competition_records.year", f.YearFrom, f.YearTo)
}

type TeacherQuery struct {
	Name       string `form:"name" binding:"max=160"`
	StaffNo    string `form:"staffNo" binding:"max=128"`
	College    string `form:"college" binding:"max=160"`
	Direction  string `form:"direction" binding:"max=160"`
	Title      string `form:"title" binding:"max=160"`
	Email      string `form:"email" binding:"max=160"`
	Phone      string `form:"phone" binding:"max=160"`
	LabTeacher *bool  `form:"labTeacher"`
	Inactive   *bool  `form:"inactive"`
}

func (f TeacherQuery) Filter(_ *gorm.DB, q *gorm.DB, a model.Account) (*gorm.DB, error) {
	if a.Role == model.MemberRole && (f.LabTeacher != nil || f.Inactive != nil) {
		return nil, ErrForbidden
	}
	q = QueryText(q, "teachers.name", f.Name)
	q = QueryText(q, "teachers.staff_no", f.StaffNo)
	q = QueryText(q, "teachers.college", f.College)
	q = QueryText(q, "teachers.direction", f.Direction)
	q = QueryText(q, "teachers.title", f.Title)
	q = QueryText(q, "teachers.email", f.Email)
	q = QueryText(q, "teachers.phone", f.Phone)
	q = QueryBool(q, "teachers.lab_teacher = ?", f.LabTeacher)
	return QueryBool(q, "teachers.inactive = ?", f.Inactive), nil
}

type DevelopmentPlanQuery struct {
	MemberIDs      []uint `form:"memberIds" binding:"max=50,dive,gt=0"`
	ProjectIDs     []uint `form:"projectIds" binding:"max=50,dive,gt=0"`
	CompetitionIDs []uint `form:"competitionIds" binding:"max=50,dive,gt=0"`
}

func (f DevelopmentPlanQuery) Filter(db, q *gorm.DB, a model.Account) (*gorm.DB, error) {
	q = QuerySet(q, "development_plans.member_id IN ?", f.MemberIDs)
	if len(f.ProjectIDs) > 0 {
		projects := Scope(db.Model(&model.Project{}).Select("projects.id").Where("projects.id IN ?", f.ProjectIDs), a, "projects")
		q = q.Where("development_plans.id IN (SELECT development_plan_id FROM development_plan_projects WHERE project_id IN (?))", projects)
	}
	q = QuerySet(q, "development_plans.id IN (SELECT development_plan_id FROM development_plan_competitions WHERE competition_id IN ?)", f.CompetitionIDs)
	return q, nil
}
