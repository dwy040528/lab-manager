package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

type workbookExportOptions struct {
	IDs                []uint   `json:"ids"`
	MemberIDs          []uint   `json:"memberIds"`
	Fields             []string `json:"fields"`
	Projects           bool     `json:"projects"`
	CompetitionRecords bool     `json:"competitionRecords"`
}

type memberExportField struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
}

func allowedMemberExportColumns(account model.Account) []column {
	columns := append([]column{}, schemas["members"]...)
	columns = append(columns, col("inactive", "停用"))
	if account.Role != model.TeacherRole {
		return columns
	}
	visible := visibleRecord(account, model.Member{}).(gin.H)
	filtered := columns[:0]
	for _, field := range columns {
		if _, ok := visible[field.key]; ok {
			filtered = append(filtered, field)
		}
	}
	return filtered
}

func (s *Server) memberExportFields(c *gin.Context) {
	fields := []memberExportField{}
	for _, field := range allowedMemberExportColumns(actor(c)) {
		fields = append(fields, memberExportField{field.key, field.title, field.key != "inactive"})
	}
	c.JSON(http.StatusOK, gin.H{"fields": fields})
}

func memberWorkbookColumns(account model.Account, fields []string) ([]column, error) {
	if fields != nil && len(fields) == 0 {
		return nil, errors.New("请选择至少一个成员字段")
	}
	columns := []column{}
	selected := map[string]bool{}
	for _, key := range fields {
		selected[key] = true
	}
	for _, field := range allowedMemberExportColumns(account) {
		if selected[field.key] || fields == nil && field.key != "inactive" {
			columns = append(columns, field)
			delete(selected, field.key)
		}
	}
	if len(selected) > 0 {
		return nil, errors.New("所选成员字段不可导出")
	}
	return columns, nil
}

// Use one bound parameter so a large selection does not exceed SQLite's bind-variable limit.
const workbookIDSet = "(SELECT value FROM json_each(?))"

func workbookIDs(ids []uint) (string, int, error) {
	unique := make(map[uint]bool, len(ids))
	for _, id := range ids {
		if id == 0 {
			return "", 0, errFormat
		}
		unique[id] = true
	}
	if len(unique) == 0 {
		return "", 0, errors.New("请勾选要导出的记录")
	}
	value, err := json.Marshal(ids)
	return string(value), len(unique), err
}

func (s *Server) exportWorkbook(c *gin.Context, kind string) {
	account := actor(c)
	options := workbookExportOptions{}
	if c.Request.Method == http.MethodPost {
		if err := readJSON(c, &options); err != nil {
			securityError(c, err)
			return
		}
	}
	if options.MemberIDs != nil && (kind != "development-plans" || options.IDs != nil) ||
		kind != "members" && (options.Fields != nil || options.Projects || options.CompetitionRecords) {
		securityError(c, errFormat)
		return
	}
	schema := schemas[kind]
	if kind == "members" {
		var err error
		schema, err = memberWorkbookColumns(account, options.Fields)
		if err != nil {
			securityError(c, err)
			return
		}
	}

	query, _, err := s.query(c, kind)
	if err != nil {
		securityError(c, err)
		return
	}
	selection, selectionColumn := options.IDs, "id"
	if options.MemberIDs != nil {
		selection, selectionColumn = options.MemberIDs, "member_id"
	}
	var selectedCount int
	if selection != nil {
		values, count, err := workbookIDs(selection)
		if err != nil {
			securityError(c, err)
			return
		}
		// A checked row stays selected across filters. Authorization scope always applies.
		query = service.Scope(s.Service.DB.Model(service.NewEntity(kind)), account, kind).
			Where(selectionColumn+" IN "+workbookIDSet, values).Order("id")
		if options.IDs != nil {
			selectedCount = count
		}
	}

	book := excelize.NewFile()
	defer book.Close()
	dest := service.NewSlice(kind)
	if err := service.PreloadVisible(query, account, kind).Find(dest).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出失败"})
		return
	}
	rows := reflect.ValueOf(dest).Elem()
	if selectedCount > 0 && rows.Len() != selectedCount {
		securityError(c, errors.New("部分勾选记录已不存在或无法导出，请刷新列表后重试"))
		return
	}
	if err := writeExportRows(book, schema, rows); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "生成文件失败"})
		return
	}
	if options.Projects || options.CompetitionRecords {
		if err := writeMemberExportRelations(s.Service.DB, account, book, dest.(*[]model.Member), schema, options); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "导出成员关联记录失败"})
			return
		}
	}
	writeWorkbook(c, kind, book)
}

func writeExportRows(book *excelize.File, schema []column, rows reflect.Value) error {
	sheet := book.GetSheetName(0)
	headers := make([]string, 0, len(schema))
	var references []column
	for _, field := range schema {
		headers = append(headers, field.title)
		switch field.kind {
		case "member", "members", "project", "projects", "competition", "competitions", "teachers":
			references = append(references, field)
		}
	}
	for _, field := range references {
		headers = append(headers, field.title+"名称")
	}
	if err := writeExportHeader(book, sheet, rows.Len(), headers); err != nil {
		return err
	}
	for i := 0; i < rows.Len(); i++ {
		record := rows.Index(i)
		values := make([]string, 0, len(headers))
		for _, field := range schema {
			value := workbookField(record, field.key)
			if field.kind == "member" && cellValue(value) != "" {
				value = workbookField(workbookRelation(record, field.key), "StudentNo")
			}
			if field.kind == "members" {
				numbers := make([]string, value.Len())
				for j := range numbers {
					numbers[j] = cellValue(workbookField(value.Index(j), "StudentNo"))
				}
				values = append(values, strings.Join(numbers, "、"))
				continue
			}
			values = append(values, cellValue(value))
		}
		for _, field := range references {
			values = append(values, strings.Join(workbookRelationNames(workbookRelation(record, field.key)), "、"))
		}
		if err := writeExportRow(book, sheet, i+2, values); err != nil {
			return err
		}
	}
	return nil
}

func workbookField(record reflect.Value, key string) reflect.Value {
	if !record.IsValid() || record.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	return record.FieldByNameFunc(func(name string) bool { return strings.EqualFold(name, key) })
}

func workbookRelation(record reflect.Value, key string) reflect.Value {
	switch key {
	case "leaderId":
		key = "Leader"
	case "memberId":
		key = "Member"
	case "projectId":
		key = "Project"
	case "competitionId":
		key = "Competition"
	}
	return workbookField(record, key)
}

func workbookRelationNames(record reflect.Value) []string {
	if !record.IsValid() {
		return nil
	}
	switch record.Kind() {
	case reflect.Pointer:
		return workbookRelationNames(record.Elem())
	case reflect.Slice:
		names := []string{}
		for i := 0; i < record.Len(); i++ {
			names = append(names, workbookRelationNames(record.Index(i))...)
		}
		return names
	case reflect.Struct:
		if name := workbookField(record, "Name"); name.IsValid() {
			label := name.String()
			if track := workbookField(record, "Track"); track.IsValid() && track.String() != "" {
				label += "（" + track.String() + "）"
			}
			return []string{label}
		}
	}
	return nil
}

func writeExportRow(book *excelize.File, sheet string, row int, values []string) error {
	for i, value := range values {
		cell, err := excelize.CoordinatesToCellName(i+1, row)
		if err != nil {
			return err
		}
		if err := book.SetCellStr(sheet, cell, excelSafe(value)); err != nil {
			return err
		}
	}
	return nil
}

func writeExportHeader(book *excelize.File, sheet string, dataRows int, headers []string) error {
	last, err := excelize.CoordinatesToCellName(len(headers), dataRows+1)
	if err != nil {
		return err
	}
	if err := book.SetSheetDimension(sheet, "A1:"+last); err != nil {
		return err
	}
	return writeExportRow(book, sheet, 1, headers)
}

func writeMemberExportRelations(db *gorm.DB, account model.Account, book *excelize.File, members *[]model.Member, schema []column, options workbookExportOptions) error {
	selected := map[string]bool{}
	for _, field := range schema {
		selected[field.key] = true
	}
	headers := []string{"成员名单行号"}
	if selected["name"] {
		headers = append(headers, "姓名")
	}
	if selected["studentNo"] {
		headers = append(headers, "学号")
	}
	ids := make([]uint, 0, len(*members))
	membersByID := make(map[uint][]string, len(*members))
	for i, member := range *members {
		ids = append(ids, member.ID)
		cells := []string{strconv.Itoa(i + 2)}
		if selected["name"] {
			cells = append(cells, member.Name)
		}
		if selected["studentNo"] {
			cells = append(cells, member.StudentNo)
		}
		membersByID[member.ID] = cells
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return err
	}

	if options.Projects && service.Allowed(account.Role, "projects", service.Read) {
		const sheet = "关联项目"
		var projects []struct {
			MemberID uint
			Name     string
			Progress string
			Leader   bool
		}
		query := service.Scope(db.Model(&model.Project{}), account, "projects").
			Select("links.member_id, projects.name, projects.progress, projects.leader_id = links.member_id AS leader").
			Joins("JOIN (SELECT id AS project_id, leader_id AS member_id FROM projects UNION SELECT project_id, member_id FROM project_members) AS links ON links.project_id = projects.id").
			Where("links.member_id IN "+workbookIDSet, string(encoded)).
			Order("links.member_id, projects.id")
		if err := query.Scan(&projects).Error; err != nil {
			return err
		}
		if _, err := book.NewSheet(sheet); err != nil {
			return err
		}
		if err := writeExportHeader(book, sheet, len(projects), append(append([]string{}, headers...), "项目名称", "成员角色", "项目进度")); err != nil {
			return err
		}
		for i, project := range projects {
			role := "项目成员"
			if project.Leader {
				role = "项目负责人"
			}
			if err := writeExportRow(book, sheet, i+2, append(membersByID[project.MemberID], project.Name, role, project.Progress)); err != nil {
				return err
			}
		}
	}

	if options.CompetitionRecords && service.Allowed(account.Role, "competition-records", service.Read) {
		const sheet = "实际参赛记录"
		var records []struct {
			MemberID uint
			Year     int
			Name     string
			Track    string
			Status   string
			Result   string
		}
		query := service.Scope(db.Model(&model.CompetitionRecord{}), account, "competition-records").
			Select("links.member_id, competition_records.year, COALESCE(competitions.name, competition_records.custom_competition) AS name, COALESCE(competitions.track, '') AS track, competition_records.status, competition_records.result").
			Joins("JOIN competition_record_members AS links ON links.competition_record_id = competition_records.id").
			Joins("LEFT JOIN competitions ON competitions.id = competition_records.competition_id").
			Where("links.member_id IN "+workbookIDSet, string(encoded)).
			Order("links.member_id, competition_records.year DESC, competition_records.id")
		if err := query.Scan(&records).Error; err != nil {
			return err
		}
		if _, err := book.NewSheet(sheet); err != nil {
			return err
		}
		if err := writeExportHeader(book, sheet, len(records), append(headers, "年份", "比赛名称", "赛道", "状态", "比赛成绩")); err != nil {
			return err
		}
		for i, record := range records {
			if err := writeExportRow(book, sheet, i+2, append(membersByID[record.MemberID], strconv.Itoa(record.Year), record.Name, record.Track, record.Status, record.Result)); err != nil {
				return err
			}
		}
	}
	return nil
}
