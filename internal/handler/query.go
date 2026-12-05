package handler

import (
	"net/url"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

func bindListQuery(c *gin.Context, dst any) error {
	raw := c.Request.URL.RawQuery
	if len(raw) > 16384 {
		return service.ErrQuery
	}
	if _, err := url.ParseQuery(raw); err != nil || c.ShouldBindQuery(dst) != nil {
		return service.ErrQuery
	}
	return nil
}

func listResponse(c *gin.Context, items any, total int64, page service.PageQuery) {
	c.JSON(200, gin.H{"items": items, "total": total, "page": page.Number(), "pageSize": page.Size()})
}

type businessQueryOptions struct {
	service.PageQuery
	Q     string `form:"q" binding:"max=160"`
	Field string `form:"field" binding:"max=40"`
}

type businessFilter interface {
	Filter(*gorm.DB, *gorm.DB, model.Account) (*gorm.DB, error)
}

func (s *Server) query(c *gin.Context, kind string) (*gorm.DB, service.PageQuery, error) {
	var request businessQueryOptions
	if err := bindListQuery(c, &request); err != nil {
		return nil, request.PageQuery, err
	}
	var filter businessFilter
	switch kind {
	case "members":
		filter = &service.MemberQuery{}
	case "assets":
		filter = &service.AssetQuery{}
	case "projects":
		filter = &service.ProjectQuery{}
	case "competitions":
		filter = &service.CompetitionQuery{}
	case "competition-records":
		filter = &service.CompetitionRecordQuery{}
	case "teachers":
		filter = &service.TeacherQuery{}
	case "development-plans":
		filter = &service.DevelopmentPlanQuery{}
	default:
		return nil, request.PageQuery, service.ErrQuery
	}
	if c.ShouldBindQuery(filter) != nil {
		return nil, request.PageQuery, service.ErrQuery
	}
	a, db := actor(c), s.Service.DB
	q := service.Scope(db.Model(service.NewEntity(kind)), a, kind)
	q, err := filter.Filter(db, q, a)
	if err != nil {
		return nil, request.PageQuery, err
	}
	q = s.legacySearch(q, kind, a, request.Q, request.Field)
	if project, ok := filter.(*service.ProjectQuery); ok {
		if prioritized, applied := project.PrioritizeMember(q, a, request.PageQuery); applied {
			return prioritized, request.PageQuery, nil
		}
	}

	ordering := businessSorts[kind]
	q, err = request.SortBy(q, ordering.fields, "id", ordering.defaults...)
	return q, request.PageQuery, err
}

var businessSorts = map[string]struct {
	fields   map[string]string
	defaults []string
}{
	"members":             {map[string]string{"id": "id", "name": "name", "studentNo": "student_no"}, []string{"CASE role WHEN '负责人' THEN 0 WHEN '助理' THEN 1 WHEN '正式' THEN 2 WHEN '待考核' THEN 3 WHEN '自定义' THEN 4 ELSE 5 END", "student_no ASC", "id DESC"}},
	"assets":              {map[string]string{"id": "id", "name": "name", "quantity": "quantity"}, []string{"id DESC"}},
	"projects":            {map[string]string{"id": "id", "name": "name"}, []string{"id DESC"}},
	"competitions":        {map[string]string{"id": "id", "name": "name", "track": "track"}, []string{"COALESCE(focus, 0) DESC", "id ASC"}},
	"competition-records": {map[string]string{"id": "id", "year": "year"}, []string{"id DESC"}},
	"teachers":            {map[string]string{"id": "id", "name": "name", "college": "college"}, []string{"COALESCE(lab_teacher, 0) DESC", "id DESC"}},
	"development-plans":   {map[string]string{"id": "id", "memberId": "member_id"}, []string{"id DESC"}},
}
