package handler

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io/fs"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
	"net/http"
	"path"
	"reflect"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	Service        service.Service
	PublicOrigin   string
	TrustedProxies []string
}

func New(db *gorm.DB) *Server {
	return &Server{Service: service.Service{DB: db}}
}

func (s *Server) Routes(staticFiles fs.FS) *gin.Engine {
	r := gin.Default()
	if err := r.SetTrustedProxies(s.TrustedProxies); err != nil {
		panic(err)
	}
	r.MaxMultipartMemory = 8 << 20
	api := r.Group("/api")
	auth := api.Group("", s.requireSession)
	s.securityRoutes(api, auth)
	auth.GET("/settings", require("settings", service.Read), s.getSettings)
	auth.GET("/dictionary", require("dictionary", service.Read), s.dictionary)
	auth.GET("/profile", require("profile", service.Read), s.getProfile)
	auth.PATCH("/profile", require("profile", service.Manage), s.updateProfile)
	auth.GET("/dashboard", require("dashboard", service.Read), s.dashboard)
	codes := auth.Group("/registration-codes", require("registration-codes", service.Manage))
	codes.GET("", s.listRegistrationPeople)
	codes.POST("/:identityType/:id", s.registrationCode)
	codes.DELETE("/:identityType/:id", s.registrationCode)
	sys := auth.Group("/system")
	sys.GET("/accounts", require("accounts", service.Read), s.listAccounts)
	sys.POST("/accounts/:id/:action", require("accounts", service.Manage), s.manageAccount)
	sys.POST("/handover/bind", require("handover", service.Manage), s.bindAdministrator)
	sys.POST("/handover", require("handover", service.Manage), s.handover)
	sys.GET("/audit", require("audit", service.Read), s.listAudit)
	sys.PUT("/settings", require("settings", service.Manage), s.updateSettings)
	dictionaries := sys.Group("/dictionary", require("dictionary", service.Manage))
	dictionaries.GET("/types", s.dictionaryTypes)
	dictionaries.GET("/:key/items", s.dictionaryItems)
	dictionaries.POST("/:key/items", s.saveDictionaryItem)
	dictionaries.PUT("/:key/items/:id", s.saveDictionaryItem)
	dictionaries.PATCH("/:key/items/:id/status", s.setDictionaryItemStatus)
	dictionaries.DELETE("/:key/items/:id", s.deleteDictionaryItem)
	dictionaries.PUT("/:key", s.updateDictionary)
	sys.POST("/backup", require("database", service.Manage), s.backup)
	sys.POST("/restore", require("database", service.Manage), s.restore)
	for _, k := range service.BusinessModules {
		g := auth.Group("/" + k)
		g.GET("", require(k, service.Read), func(c *gin.Context) { s.list(c, k) })
		g.GET("/:id", require(k, service.Read), func(c *gin.Context) { s.detail(c, k) })
		if k != "competitions" {
			g.GET("/:id/related", require(k, service.Read), func(c *gin.Context) { s.related(c, k) })
		}
		g.GET("/template", require(k, service.Import), func(c *gin.Context) { s.workbookTemplate(c, k) })
		g.GET("/export", require(k, service.Export), func(c *gin.Context) { s.exportWorkbook(c, k) })
		g.POST("/export", require(k, service.Export), func(c *gin.Context) { s.exportWorkbook(c, k) })
		if k == "members" {
			g.GET("/export/fields", require(k, service.Export), s.memberExportFields)
		}
		g.POST("/import/preview", require(k, service.Import), func(c *gin.Context) { s.importFile(c, k, true) })
		g.POST("/import", require(k, service.Import), func(c *gin.Context) { s.importFile(c, k, false) })
		g.POST("", require(k, service.Manage), func(c *gin.Context) { s.save(c, k, false) })
		g.PUT("/:id", require(k, service.Manage), func(c *gin.Context) { s.save(c, k, true) })
		g.DELETE("/:id", require(k, service.Manage), func(c *gin.Context) { s.remove(c, k) })
	}
	fileServer := http.FileServer(http.FS(staticFiles))
	r.NoRoute(func(c *gin.Context) {
		if c.Request.URL.Path == "/api" || strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(404, gin.H{"error": "接口不存在"})
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Status(http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+c.Request.URL.Path), "/")
		if name != "" {
			if info, err := fs.Stat(staticFiles, name); err == nil && !info.IsDir() {
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
				c.Status(http.StatusNotFound)
				return
			}
		}
		index, err := fs.ReadFile(staticFiles, "index.html")
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", index)
	})
	return r
}

var searchColumns = map[string][]string{"teachers": {"name", "staff_no", "college", "title", "direction", "email", "phone"}, "members": {"student_no", "name", "major", "role", "direction", "skills", "goals"}, "assets": {"name", "model", "usage", "stock_date"}, "projects": {"name", "natures", "progress"}, "competitions": {"name", "track", "level", "catalog", "department", "major_mode", "majors", "grades"}, "competition-records": {"year", "custom_competition", "result", "status", "custom_project"}, "development-plans": {}}

const projectTeacherSearch = "EXISTS (SELECT 1 FROM teachers t JOIN project_teachers pt ON pt.teacher_id=t.id WHERE pt.project_id=projects.id AND t.name LIKE ?)"
const recordTeacherSearch = "EXISTS (SELECT 1 FROM teachers t JOIN competition_record_teachers rt ON rt.teacher_id=t.id WHERE rt.competition_record_id=competition_records.id AND t.name LIKE ?)"

var relatedSearch = map[string][]string{
	"projects":            {projectTeacherSearch, "EXISTS (SELECT 1 FROM members m WHERE (m.id = projects.leader_id OR m.id IN (SELECT member_id FROM project_members WHERE project_id = projects.id)) AND (m.name LIKE ? OR m.student_no LIKE ?))", "EXISTS (SELECT 1 FROM competitions c JOIN project_competitions pc ON pc.competition_id=c.id WHERE pc.project_id=projects.id AND (c.name LIKE ? OR c.track LIKE ?))"},
	"competition-records": {recordTeacherSearch, "EXISTS (SELECT 1 FROM competitions c WHERE c.id=competition_records.competition_id AND (c.name LIKE ? OR c.track LIKE ?))", "EXISTS (SELECT 1 FROM members m JOIN competition_record_members rm ON rm.member_id=m.id WHERE rm.competition_record_id=competition_records.id AND (m.name LIKE ? OR m.student_no LIKE ?))", "EXISTS (SELECT 1 FROM projects p WHERE p.id=competition_records.project_id AND (p.name LIKE ? OR CAST(p.id AS TEXT) LIKE ?))"},
	"development-plans":   {"EXISTS (SELECT 1 FROM members m WHERE m.id=development_plans.member_id AND (m.name LIKE ? OR m.student_no LIKE ? OR m.major LIKE ?))", "EXISTS (SELECT 1 FROM projects p JOIN development_plan_projects dp ON dp.project_id=p.id WHERE dp.development_plan_id=development_plans.id AND p.name LIKE ?)", "EXISTS (SELECT 1 FROM competitions c JOIN development_plan_competitions dc ON dc.competition_id=c.id WHERE dc.development_plan_id=development_plans.id AND (c.name LIKE ? OR c.track LIKE ?))"},
}
var filterExpressions = map[string]map[string]string{
	"members":             {"studentNo": "student_no LIKE ?", "name": "name LIKE ?", "major": "major LIKE ?", "role": "role LIKE ?", "goals": "goals LIKE ?", "direction": "direction LIKE ?", "skills": "skills LIKE ?"},
	"assets":              {"name": "name LIKE ?", "model": "model LIKE ?", "usage": "usage LIKE ?", "stockDate": "stock_date LIKE ?"},
	"projects":            {"name": "name LIKE ?", "teachers": projectTeacherSearch, "natures": "natures LIKE ?", "progress": "progress LIKE ?", "leaderId": "EXISTS (SELECT 1 FROM members m WHERE m.id=projects.leader_id AND (m.name LIKE ? OR m.student_no LIKE ?))", "members": "EXISTS (SELECT 1 FROM members m JOIN project_members pm ON pm.member_id=m.id WHERE pm.project_id=projects.id AND (m.name LIKE ? OR m.student_no LIKE ?))", "competitions": "EXISTS (SELECT 1 FROM competitions c JOIN project_competitions pc ON pc.competition_id=c.id WHERE pc.project_id=projects.id AND (c.name LIKE ? OR c.track LIKE ?))"},
	"competitions":        {"name": "name LIKE ?", "track": "track LIKE ?", "focus": "CAST(focus AS TEXT) LIKE ?", "level": "level LIKE ?", "catalog": "catalog LIKE ?", "department": "department LIKE ?", "majorMode": "CASE WHEN major_mode = '自定义' THEN majors ELSE major_mode END LIKE ?", "majors": "majors LIKE ?", "grades": "grades LIKE ?"},
	"competition-records": {"teachers": recordTeacherSearch, "year": "CAST(year AS TEXT) LIKE ?", "competitionId": "EXISTS (SELECT 1 FROM competitions c WHERE c.id=competition_records.competition_id AND (c.name LIKE ? OR c.track LIKE ?)) OR custom_competition LIKE ?", "result": "result LIKE ?", "status": "status LIKE ?", "members": "EXISTS (SELECT 1 FROM members m JOIN competition_record_members rm ON rm.member_id=m.id WHERE rm.competition_record_id=competition_records.id AND (m.name LIKE ? OR m.student_no LIKE ?))", "projectId": "EXISTS (SELECT 1 FROM projects p WHERE p.id=competition_records.project_id AND p.name LIKE ?) OR custom_project LIKE ?"},
	"development-plans":   {"memberId": "EXISTS (SELECT 1 FROM members m WHERE m.id=development_plans.member_id AND (m.name LIKE ? OR m.student_no LIKE ? OR m.major LIKE ?))", "projects": "EXISTS (SELECT 1 FROM projects p JOIN development_plan_projects dp ON dp.project_id=p.id WHERE dp.development_plan_id=development_plans.id AND p.name LIKE ?)", "competitions": "EXISTS (SELECT 1 FROM competitions c JOIN development_plan_competitions dc ON dc.competition_id=c.id WHERE dc.development_plan_id=development_plans.id AND (c.name LIKE ? OR c.track LIKE ?))"},
}

func (s *Server) query(c *gin.Context, kind string) *gorm.DB {
	a := actor(c)
	q := service.Scope(s.Service.DB.Model(service.NewEntity(kind)), a, kind)
	if kind == "teachers" {
		q = q.Order("COALESCE(lab_teacher, 0) DESC").Order("id DESC")
		switch c.Query("labTeacher") {
		case "true":
			q = q.Where("lab_teacher = ?", true)
		case "false":
			q = q.Where("lab_teacher = ?", false)
		}
	}
	key := strings.TrimSpace(c.Query("q"))
	cols, relations, filters := searchColumns[kind], relatedSearch[kind], filterExpressions[kind]
	memberDirectory := a.Role == model.MemberRole && kind == "members"
	if memberDirectory {
		cols = []string{"name", "student_no", "major", "role"}
	}
	if a.Role == model.MemberRole && kind == "teachers" {
		cols, filters = []string{"name", "college", "direction"}, nil
	}
	if a.Role == model.TeacherRole && kind == "members" {
		cols, filters = []string{"name", "student_no", "major", "role"}, nil
	}
	if a.Role == model.MemberRole {
		switch kind {
		case "assets":
			cols, filters = []string{"name", "model"}, map[string]string{"name": "name LIKE ?", "model": "model LIKE ?"}
		case "projects":
			cols, relations, filters = []string{"name", "progress"}, nil, map[string]string{"name": "name LIKE ?", "progress": "progress LIKE ?"}
		case "competition-records":
			cols, relations, filters = []string{"year", "custom_competition", "result", "status"}, relatedSearch[kind][:1], nil
		case "development-plans":
			cols, relations, filters = nil, nil, nil
		}
	}
	if field := c.Query("field"); field != "" && key != "" {
		if expr, ok := filters[field]; ok {
			if memberDirectory {
				switch field {
				case "goals", "direction", "skills":
					q = q.Where("members.id = ?", a.IdentityID)
				}
			}
			if filter, ok := service.FilterDynamicDictionary(q, kind+"."+field, key); ok {
				return filter
			}
			if kind == "competitions" && field == "focus" {
				if key == "是" {
					key = "1"
				} else if key == "否" {
					key = "0"
				}
			}
			args := make([]any, strings.Count(expr, "?"))
			for i := range args {
				args[i] = "%" + key + "%"
			}
			return q.Where("("+expr+")", args...)
		}
	}
	if key != "" {
		parts := make([]string, 0, len(cols)+len(relations))
		args := make([]any, 0, len(cols))
		for _, col := range cols {
			parts = append(parts, col+" LIKE ?")
			args = append(args, "%"+key+"%")
		}
		for _, expr := range relations {
			parts = append(parts, expr)
			for i := 0; i < strings.Count(expr, "?"); i++ {
				args = append(args, "%"+key+"%")
			}
		}
		if memberDirectory {
			parts = append(parts, "(members.id = ? AND (goals LIKE ? OR direction LIKE ? OR skills LIKE ?))")
			args = append(args, a.IdentityID, "%"+key+"%", "%"+key+"%", "%"+key+"%")
		}
		if len(parts) > 0 {
			q = q.Where("("+strings.Join(parts, " OR ")+")", args...)
		}
	}
	return q
}

func (s *Server) list(c *gin.Context, kind string) {
	q := s.query(c, kind)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		c.JSON(500, gin.H{"error": "查询失败"})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	dest := service.NewSlice(kind)
	if kind == "projects" && (actor(c).Role == model.Admin || actor(c).Role == model.Agent) {
		if member, err := strconv.ParseUint(c.Query("memberFirst"), 10, 32); err == nil && member > 0 {
			q = q.Order(fmt.Sprintf("CASE WHEN leader_id = %d OR id IN (SELECT project_id FROM project_members WHERE member_id = %d) THEN 0 ELSE 1 END", member, member))
		}
	}
	if kind == "members" {
		q = q.Order("CASE role WHEN '负责人' THEN 0 WHEN '助理' THEN 1 WHEN '正式' THEN 2 WHEN '待考核' THEN 3 WHEN '自定义' THEN 4 ELSE 5 END").Order("student_no ASC")
	}
	if kind != "teachers" {
		q = q.Order("id DESC")
	}
	if err := service.PreloadVisible(q, actor(c), kind).Offset((page - 1) * size).Limit(size).Find(dest).Error; err != nil {
		c.JSON(500, gin.H{"error": "查询失败"})
		return
	}
	c.JSON(200, gin.H{"items": visibleList(actor(c), dest), "total": total, "page": page, "pageSize": size})
}
func idParam(c *gin.Context) uint { n, _ := strconv.ParseUint(c.Param("id"), 10, 32); return uint(n) }

func (s *Server) detail(c *gin.Context, kind string) {
	id := idParam(c)
	if id == 0 {
		securityError(c, errFormat)
		return
	}
	a := actor(c)
	db := s.Service.DB
	if err := service.CheckScope(db, a, kind, id); err != nil {
		securityError(c, err)
		return
	}
	dest := service.NewEntity(kind)
	if err := service.PreloadVisible(service.Scope(db, a, kind), a, kind).Take(dest, id).Error; err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, visibleRecord(a, reflect.ValueOf(dest).Elem().Interface()))
}

func (s *Server) related(c *gin.Context, kind string) {
	id := idParam(c)
	if id == 0 {
		securityError(c, errFormat)
		return
	}
	db, a := s.Service.DB, actor(c)
	if err := service.CheckScope(db, a, kind, id); err != nil {
		securityError(c, err)
		return
	}
	out := gin.H{}
	load := func(key, module, condition string, args ...any) error {
		if !service.Allowed(a.Role, module, service.Read) {
			return nil
		}
		rows := service.NewSlice(module)
		q := service.PreloadVisible(service.Scope(db.Model(service.NewEntity(module)), a, module), a, module)
		if err := q.Where(condition, args...).Find(rows).Error; err != nil {
			return err
		}
		out[key] = visibleList(a, rows)
		return nil
	}
	var err error
	switch kind {
	case "members":
		err = load("projects", "projects", "(leader_id = ? OR id IN (SELECT project_id FROM project_members WHERE member_id = ?))", id, id)
		if err == nil {
			err = load("records", "competition-records", "id IN (SELECT competition_record_id FROM competition_record_members WHERE member_id = ?)", id)
		}
		if err == nil {
			err = load("plans", "development-plans", "member_id = ?", id)
		}
	case "projects":
		err = load("records", "competition-records", "project_id = ?", id)
		if err == nil {
			err = load("plans", "development-plans", "id IN (SELECT development_plan_id FROM development_plan_projects WHERE project_id = ?)", id)
		}
	}
	if err != nil {
		securityError(c, err)
		return
	}
	c.JSON(200, out)
}

func businessSnapshot(tx *gorm.DB, kind string, id uint) (string, error) {
	record := service.NewEntity(kind)
	if err := service.Preload(tx, kind).First(record, id).Error; err != nil {
		return "", err
	}
	return snapshot(record), nil
}

func (s *Server) save(c *gin.Context, kind string, update bool) {
	dest := service.NewEntity(kind)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	if err := c.ShouldBindJSON(dest); err != nil {
		securityError(c, errFormat)
		return
	}
	var id uint
	if update {
		id = idParam(c)
		if id == 0 {
			securityError(c, errFormat)
			return
		}
	}
	action := "create"
	if update {
		action = "update"
	}
	entry := &model.Audit{Module: kind, Action: action, ObjectID: id}
	err := s.write(c, entry, func(tx *gorm.DB, a model.Account) error {
		if id != 0 {
			if err := service.CheckScope(tx, a, kind, id); err != nil {
				return err
			}
			var err error
			entry.Before, err = businessSnapshot(tx, kind, id)
			if err != nil {
				return err
			}
		}
		if err := s.Service.SaveAs(tx, a, kind, dest, id); err != nil {
			return err
		}
		if id == 0 {
			entry.ObjectID = uint(reflect.ValueOf(dest).Elem().FieldByName("ID").Uint())
		}
		var err error
		entry.After, err = businessSnapshot(tx, kind, entry.ObjectID)
		return err
	})
	mutationResult(c, err)
}

func (s *Server) remove(c *gin.Context, kind string) {
	id := idParam(c)
	if id == 0 {
		securityError(c, errFormat)
		return
	}
	entry := &model.Audit{Module: kind, Action: "delete", ObjectID: id}
	err := s.write(c, entry, func(tx *gorm.DB, a model.Account) error {
		if err := service.CheckScope(tx, a, kind, id); err != nil {
			return err
		}
		var err error
		entry.Before, err = businessSnapshot(tx, kind, id)
		if err != nil {
			return err
		}
		return s.Service.DeleteAs(tx, a, kind, id)
	})
	mutationResult(c, err)
}

func (s *Server) dashboard(c *gin.Context) {
	db := s.Service.DB
	out := gin.H{}
	a := actor(c)
	if a.Role == model.MemberRole {
		for key, kind := range map[string]string{"members": "members", "assets": "assets", "competitions": "competitions", "projects": "projects", "yearRecords": "competition-records"} {
			var n int64
			if err := service.Scope(db.Model(service.NewEntity(kind)), a, kind).Count(&n).Error; err != nil {
				c.Status(500)
				return
			}
			out[key] = n
		}
		c.JSON(200, out)
		return
	}
	for name, entity := range map[string]any{"members": &model.Member{}, "assets": &model.Asset{}, "projects": &model.Project{}, "competitions": &model.Competition{}, "plans": &model.DevelopmentPlan{}} {
		var n int64
		db.Model(entity).Count(&n)
		out[name] = n
	}
	for name, query := range map[string]struct {
		entity any
		where  string
		arg    any
	}{"formal": {&model.Member{}, "role IN ?", []string{"正式", "负责人"}}, "probation": {&model.Member{}, "role = ?", "待考核"}, "developing": {&model.Project{}, "progress = ?", "开发中"}, "completed": {&model.Project{}, "progress = ?", "已完成"}, "optimizing": {&model.Project{}, "progress = ?", "优化中"}, "focus": {&model.Competition{}, "focus = ?", true}, "yearRecords": {&model.CompetitionRecord{}, "year = ?", time.Now().Year()}} {
		var n int64
		db.Model(query.entity).Where(query.where, query.arg).Count(&n)
		out[name] = n
	}
	var n int64
	db.Model(&model.CompetitionRecord{}).Where("year = ? AND status = ?", time.Now().Year(), "已完成").Count(&n)
	out["yearCompleted"] = n
	var yearly []struct {
		Year  int   `json:"year"`
		Count int64 `json:"count"`
	}
	db.Model(&model.CompetitionRecord{}).Select("year, count(*) as count").Group("year").Order("year DESC").Scan(&yearly)
	out["recordsByYear"] = yearly
	c.JSON(200, out)
}

func entityID(entity any) uint { return uint(reflect.ValueOf(entity).Elem().FieldByName("ID").Uint()) }
