package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"io"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

type column struct{ key, title, kind string }

func col(key, title string) column         { return column{key, title, ""} }
func typed(key, title, kind string) column { return column{key, title, kind} }

var schemas = map[string][]column{
	"teachers":            {col("id", "ID"), col("name", "姓名"), col("college", "学院"), col("staffNo", "工号"), col("direction", "指导方向"), col("notes", "备注"), col("title", "职称"), col("email", "邮箱"), col("phone", "手机号"), typed("labTeacher", "是否为实验室指导老师", "bool")},
	"members":             {col("id", "ID"), col("studentNo", "学号"), col("major", "专业"), col("name", "姓名"), typed("goals", "目标", "multi"), col("direction", "近期技术方向"), col("skills", "拥有技能"), col("role", "职责"), col("customRole", "自定义职责"), col("notes", "备注")},
	"assets":              {col("id", "ID"), col("name", "名称"), typed("quantity", "数量", "number"), col("model", "品牌型号"), col("usage", "使用情况"), col("stockDate", "入库日期"), col("notes", "备注")},
	"competitions":        {col("id", "ID"), col("track", "赛道"), col("name", "竞赛名称"), typed("focus", "是否重点关注", "bool"), col("level", "校内认定级别"), col("catalog", "全国竞赛目录"), col("department", "校内负责单位"), col("organizer", "主办单位"), col("description", "比赛简介"), col("eventTime", "预计比赛时间"), col("preparation", "建议准备时间"), col("majorMode", "适配专业方向"), typed("majors", "自定义专业方向", "multi"), typed("grades", "建议年级", "multi")},
	"projects":            {col("id", "ID"), col("name", "项目名称"), typed("leaderId", "项目负责人", "member"), typed("members", "项目成员", "members"), typed("teachers", "指导老师", "teachers"), typed("natures", "项目性质", "multi"), col("progress", "项目进度"), col("progressDescription", "进度描述"), col("software", "软件资源"), col("hardware", "硬件资源"), typed("competitions", "关联竞赛", "competitions"), col("repository", "仓库地址"), col("notes", "备注")},
	"competition-records": {col("id", "ID"), typed("year", "年份", "number"), typed("competitionId", "竞赛", "competition"), col("customCompetition", "自定义比赛名称"), col("result", "比赛成绩"), col("status", "状态"), typed("members", "成员", "members"), typed("teachers", "指导老师", "teachers"), col("projectMode", "关联项目方式"), typed("projectId", "关联项目", "project"), col("customProject", "自定义项目名称")},
	"development-plans":   {col("id", "ID"), typed("memberId", "成员", "member"), typed("projects", "关联项目", "projects"), typed("competitions", "计划参加竞赛", "competitions")},
}
var examples = map[string]map[string]string{
	"members":             {"studentNo": "20260001", "major": "计算机", "name": "张三", "skills": "Go、Python", "role": "正式"},
	"assets":              {"name": "显示器", "quantity": "1", "model": "示例型号", "stockDate": "2026-01-01"},
	"competitions":        {"name": "示例竞赛", "track": "软件", "focus": "是", "majorMode": "全专业", "grades": "大一、大二"},
	"projects":            {"name": "示例项目", "leaderId": "20260001", "members": "20260002", "teachers": "李老师", "progress": "开发中", "competitions": "1"},
	"competition-records": {"year": "2026", "competitionId": "1", "status": "进行中", "members": "20260001", "projectMode": "已有项目", "projectId": "1"},
	"development-plans":   {"memberId": "20260001", "projects": "1", "competitions": "1"},
}

func splitValues(v string) []string {
	f := strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune(",，、;；", r) })
	out := []string{}
	for _, x := range f {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}
func matchID(db *gorm.DB, kind, value string) (uint, error) {
	value = strings.TrimSpace(value)
	var ids []uint
	switch kind {
	case "member":
		db.Model(&model.Member{}).Where("student_no = ?", value).Pluck("id", &ids)
		if len(ids) == 0 {
			db.Model(&model.Member{}).Where("name = ?", value).Pluck("id", &ids)
		}
	case "project", "competition", "teacher":
		var entity any = &model.Project{}
		if kind == "competition" {
			entity = &model.Competition{}
		} else if kind == "teacher" {
			entity = &model.Teacher{}
		}
		if n, err := strconv.ParseUint(value, 10, 32); err == nil {
			db.Model(entity).Where("id = ?", n).Pluck("id", &ids)
		} else if kind == "competition" && strings.Contains(value, "|") {
			parts := strings.SplitN(value, "|", 2)
			db.Model(entity).Where("name = ? AND track = ?", strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])).Pluck("id", &ids)
		} else {
			db.Model(entity).Where("name = ?", value).Pluck("id", &ids)
		}
	}
	if len(ids) != 1 {
		return 0, errors.New("关联对象不存在或无法唯一匹配，请提供明确标识")
	}
	return ids[0], nil
}
func parseRow(db *gorm.DB, kind string, headers map[string]int, row []string, ignoreID bool) (any, uint, error) {
	data := map[string]any{}
	var id uint
	for _, c := range schemas[kind] {
		i, ok := headers[c.title]
		if !ok {
			continue
		}
		v := ""
		if i < len(row) {
			v = strings.TrimSpace(row[i])
		}
		if c.key == "id" {
			if !ignoreID && v != "" {
				n, e := strconv.ParseUint(v, 10, 32)
				if e != nil {
					return nil, 0, fmt.Errorf("%s：ID 格式无效", c.title)
				}
				id = uint(n)
			}
			continue
		}
		switch c.kind {
		case "multi":
			data[c.key] = splitValues(v)
		case "bool":
			if v != "" && v != "是" && v != "否" && v != "true" && v != "false" {
				return nil, 0, fmt.Errorf("%s：请填写是或否", c.title)
			}
			data[c.key] = v == "是" || v == "true"
		case "number":
			if c.key == "quantity" && v == "" {
				continue
			}
			n, e := strconv.Atoi(v)
			if e != nil {
				return nil, 0, fmt.Errorf("%s：数字格式无效", c.title)
			}
			data[c.key] = n
		case "member", "project", "competition":
			if v != "" {
				n, e := matchID(db, c.kind, v)
				if e != nil {
					return nil, 0, fmt.Errorf("%s：%v", c.title, e)
				}
				data[c.key] = n
			} else if c.key == "leaderId" || c.key == "memberId" {
				data[c.key] = 0
			} else {
				data[c.key] = nil
			}
		case "members", "projects", "competitions", "teachers":
			typ := strings.TrimSuffix(c.kind, "s")
			a := []map[string]uint{}
			for _, part := range splitValues(v) {
				n, e := matchID(db, typ, part)
				if e != nil {
					return nil, 0, fmt.Errorf("%s：%v", c.title, e)
				}
				a = append(a, map[string]uint{"id": n})
			}
			data[c.key] = a
		default:
			data[c.key] = v
		}
	}
	raw, _ := json.Marshal(data)
	entity := service.NewEntity(kind)
	if err := json.Unmarshal(raw, entity); err != nil {
		return nil, 0, errors.New("数据格式无效")
	}
	return entity, id, nil
}
func duplicateID(db *gorm.DB, kind string, e any, id uint) uint {
	if id != 0 {
		var n int64
		db.Model(service.NewEntity(kind)).Where("id = ?", id).Count(&n)
		if n > 0 {
			return id
		}
		return 0
	}
	switch x := e.(type) {
	case *model.Member:
		db.Model(x).Where("student_no = ?", x.StudentNo).Pluck("id", &id)
	case *model.Competition:
		db.Model(x).Where("name = ? AND track = ?", x.Name, x.Track).Pluck("id", &id)
	case *model.DevelopmentPlan:
		db.Model(x).Where("member_id = ?", x.MemberID).Pluck("id", &id)
	}
	return id
}
func (s *Server) importFile(c *gin.Context, kind string, preview bool) {
	entry := &model.Audit{Module: kind, Action: "import"}
	attempted := false
	defer func() {
		if !preview && !attempted {
			s.auditFailure(c, entry)
		}
	}()
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 10<<20)
	file, head, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(400, gin.H{"error": "请选择不超过 10 MB 的 Excel 文件"})
		return
	}
	defer file.Close()
	if !strings.HasSuffix(strings.ToLower(head.Filename), ".xlsx") {
		c.JSON(400, gin.H{"error": "仅支持 .xlsx 文件"})
		return
	}
	data, err := io.ReadAll(file)
	if err != nil {
		c.JSON(400, gin.H{"error": "读取文件失败"})
		return
	}
	book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 16 << 20})
	if err != nil {
		c.JSON(400, gin.H{"error": "Excel 文件无效"})
		return
	}
	defer book.Close()
	sheets := book.GetSheetList()
	if len(sheets) == 0 {
		c.JSON(400, gin.H{"error": "工作表为空"})
		return
	}
	rows, err := book.GetRows(sheets[0])
	if err != nil || len(rows) < 1 || len(rows) > 5001 {
		c.JSON(400, gin.H{"error": "文件为空或超过 5000 行"})
		return
	}
	headers := map[string]int{}
	for i, h := range rows[0] {
		headers[strings.TrimSpace(h)] = i
	}
	for _, col := range schemas[kind] {
		if _, ok := headers[col.title]; !ok && !(kind == "teachers" && (col.key == "staffNo" || col.key == "direction" || col.key == "notes")) && col.key != "quantity" && col.key != "college" && !(kind == "competition-records" && col.key == "teachers") {
			c.JSON(400, gin.H{"error": "缺少表头：" + col.title})
			return
		}
	}
	mode := c.PostForm("mode")
	if mode != "create" && mode != "upsert" {
		c.JSON(400, gin.H{"error": "请选择导入模式"})
		return
	}
	newTeachers := kind == "teachers" && mode == "create"
	issues := []gin.H{}
	previewRows := []gin.H{}
	valid := 0
	sentinel := errors.New("rollback")
	before, after := []json.RawMessage{}, []json.RawMessage{}
	apply := func(tx *gorm.DB, account model.Account) error {
		for i, row := range rows[1:] {
			empty := true
			for _, v := range row {
				if strings.TrimSpace(v) != "" {
					empty = false
					break
				}
			}
			if empty {
				continue
			}
			e, id, err := parseRow(tx, kind, headers, row, newTeachers)
			if err == nil {
				existing := duplicateID(tx, kind, e, id)
				if existing != 0 && mode == "create" {
					err = errors.New("记录已存在")
				} else if id != 0 && existing == 0 {
					err = errors.New("指定的 ID 不存在")
					if kind == "teachers" {
						err = errors.New("指定的 ID 不存在，导入其他数据库的老师请选择仅新增")
					}
				} else {
					if member, ok := e.(*model.Member); ok && existing != 0 {
						var old model.Member
						if err = tx.Select("inactive").First(&old, existing).Error; err != nil {
							return err
						}
						member.Inactive = old.Inactive
					}
					if teacher, ok := e.(*model.Teacher); ok && existing != 0 {
						var old model.Teacher
						if err = tx.First(&old, existing).Error; err != nil {
							return err
						}
						teacher.Inactive = old.Inactive
						if _, ok := headers["工号"]; !ok {
							teacher.StaffNo = old.StaffNo
						}
						if _, ok := headers["指导方向"]; !ok {
							teacher.Direction = old.Direction
						}
						if _, ok := headers["备注"]; !ok {
							teacher.Notes = old.Notes
						}
						if _, hasCollege := headers["学院"]; !hasCollege {
							var previous model.Teacher
							err = tx.Select("college").First(&previous, existing).Error
							teacher.College = previous.College
						}
					}
					if err == nil {
						if !preview && existing != 0 {
							previous, snapshotErr := businessSnapshot(tx, kind, existing)
							if snapshotErr != nil {
								return snapshotErr
							}
							before = append(before, json.RawMessage(previous))
						}
						err = s.Service.SaveAs(tx, account, kind, e, existing)
						if err == nil && !preview {
							savedID := existing
							if savedID == 0 {
								savedID = entityID(e)
							}
							saved, snapshotErr := businessSnapshot(tx, kind, savedID)
							if snapshotErr != nil {
								return snapshotErr
							}
							after = append(after, json.RawMessage(saved))
						}
					}
				}
			}
			if err != nil {
				field := map[string]string{"members": "学号", "assets": "ID", "projects": "ID", "competitions": "竞赛名称", "competition-records": "ID", "development-plans": "成员"}[kind]
				for _, col := range schemas[kind] {
					if strings.Contains(err.Error(), col.title) {
						field = col.title
						break
					}
				}
				issues = append(issues, gin.H{"row": i + 2, "field": field, "message": err.Error()})
			} else {
				valid++
				if preview {
					values := map[string]string{}
					for _, col := range schemas[kind] {
						if newTeachers && col.key == "id" {
							continue
						}
						idx, present := headers[col.title]
						if present && idx < len(row) {
							values[col.title] = strings.TrimSpace(row[idx])
						}
					}
					previewRows = append(previewRows, gin.H{"row": i + 2, "values": values})
				}
			}
		}
		if preview || len(issues) > 0 {
			return sentinel
		}
		entry.Before, entry.After, entry.Count = snapshot(before), snapshot(after), valid
		return nil
	}
	if preview {
		err = s.Service.DB.Transaction(func(tx *gorm.DB) error {
			account, _, err := s.session(c, tx)
			if err != nil {
				return err
			}
			if err = currentPermission(c, account); err != nil {
				return err
			}
			return apply(tx, account)
		})
	} else {
		attempted = true
		err = s.write(c, entry, func(tx *gorm.DB, account model.Account) error { return apply(tx, account) })
	}
	if errors.Is(err, errSession) || errors.Is(err, errPasswordRequired) || errors.Is(err, service.ErrForbidden) {
		securityError(c, err)
		return
	}
	if err != nil && !errors.Is(err, sentinel) {
		c.JSON(500, gin.H{"error": "导入失败"})
		return
	}
	c.JSON(200, gin.H{"valid": valid, "errors": issues, "preview": previewRows, "imported": !preview && len(issues) == 0})
}
func excelSafe(v string) string {
	if len(v) > 0 && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
func cellValue(v reflect.Value) string {
	if !v.IsValid() {
		return ""
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		return cellValue(v.Elem())
	}
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return "是"
		}
		return "否"
	case reflect.Slice:
		parts := []string{}
		for i := 0; i < v.Len(); i++ {
			parts = append(parts, cellValue(v.Index(i)))
		}
		return strings.Join(parts, "、")
	case reflect.Struct:
		id := v.FieldByName("ID")
		if id.IsValid() {
			return fmt.Sprint(id.Interface())
		}
		return ""
	default:
		return fmt.Sprint(v.Interface())
	}
}
func (s *Server) workbook(c *gin.Context, kind string, template bool) {
	book := excelize.NewFile()
	defer book.Close()
	sheet := book.GetSheetName(0)
	schema := schemas[kind]
	for i, col := range schema {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		book.SetCellStr(sheet, cell, col.title)
	}
	if template {
		items, err := service.DictionaryItems(s.Service.DB.Where("type_code LIKE ? AND enabled = ?", kind+".%", true), "")
		if err != nil {
			securityError(c, err)
			return
		}
		choices := make(map[string][]model.DictionaryItem)
		for _, item := range items {
			choices[item.TypeCode] = append(choices[item.TypeCode], item)
		}
		book.NewSheet("填写说明")
		book.SetCellStr("填写说明", "A1", "第一行是字段名称；ID 留空表示新增。成员使用学号，项目和竞赛使用 ID；指导老师使用唯一姓名或 ID，多值以顿号分隔。")
		if kind == "teachers" {
			book.SetCellStr("填写说明", "A1", "仅新增会忽略表内 ID 并自动分配。新增或更新时，ID 留空表示新增，已有老师请填写当前系统的 ID。")
		}
		book.SetCellStr("填写说明", "A2", "以下为示例，实际数据请填写在第一个工作表。自定义比赛和项目按业务要求填写。")
		const choicesSheet = "字典选项"
		choiceRow := 2
		if len(items) > 0 {
			book.SetCellStr("填写说明", "A3", "字典字段请使用「字典选项」工作表中的字典值。已有记录更新时可保留原有的停用值。")
			book.NewSheet(choicesSheet)
			book.SetSheetRow(choicesSheet, "A1", &[]string{"字段", "字典值", "显示名称"})
		}
		for i, col := range schema {
			header, _ := excelize.CoordinatesToCellName(i+1, 4)
			value, _ := excelize.CoordinatesToCellName(i+1, 5)
			book.SetCellStr("填写说明", header, col.title)
			example := examples[kind][col.key]
			options := choices[kind+"."+col.key]
			if example == "" && len(options) > 0 {
				example = options[0].Value
			}
			book.SetCellStr("填写说明", value, example)
			for _, option := range options {
				cell, _ := excelize.CoordinatesToCellName(1, choiceRow)
				book.SetSheetRow(choicesSheet, cell, &[]string{col.title, option.Value, option.Label})
				choiceRow++
			}
		}
	} else {
		dest := service.NewSlice(kind)
		if err := service.PreloadVisible(s.query(c, kind), actor(c), kind).Find(dest).Error; err != nil {
			c.JSON(500, gin.H{"error": "导出失败"})
			return
		}
		values := reflect.ValueOf(dest).Elem()
		extra := []column{}
		for _, col := range schema {
			if col.kind == "member" || col.kind == "members" || col.kind == "project" || col.kind == "projects" || col.kind == "competition" || col.kind == "competitions" || col.kind == "teachers" {
				extra = append(extra, col)
			}
		}
		for i, col := range extra {
			cell, _ := excelize.CoordinatesToCellName(len(schema)+i+1, 1)
			book.SetCellStr(sheet, cell, col.title+"名称")
		}
		for i := 0; i < values.Len(); i++ {
			row := values.Index(i)
			for j, col := range schema {
				field := row.FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, col.key) })
				value := ""
				if field.IsValid() {
					value = cellValue(field)
				}
				if col.kind == "member" && value != "" {
					name := "Member"
					if col.key == "leaderId" {
						name = "Leader"
					}
					member := row.FieldByName(name)
					if member.IsValid() {
						value = member.FieldByName("StudentNo").String()
					}
				}
				if col.kind == "members" {
					parts := []string{}
					for k := 0; k < field.Len(); k++ {
						parts = append(parts, field.Index(k).FieldByName("StudentNo").String())
					}
					value = strings.Join(parts, "、")
				}
				cell, _ := excelize.CoordinatesToCellName(j+1, i+2)
				book.SetCellStr(sheet, cell, excelSafe(value))
			}
			for j, col := range extra {
				name := col.key
				switch col.key {
				case "leaderId":
					name = "Leader"
				case "memberId":
					name = "Member"
				case "projectId":
					name = "Project"
				case "competitionId":
					name = "Competition"
				}
				field := row.FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, name) })
				names := []string{}
				var add func(reflect.Value)
				add = func(v reflect.Value) {
					if !v.IsValid() {
						return
					}
					if v.Kind() == reflect.Pointer {
						if v.IsNil() {
							return
						}
						add(v.Elem())
						return
					}
					if v.Kind() == reflect.Slice {
						for k := 0; k < v.Len(); k++ {
							add(v.Index(k))
						}
						return
					}
					if v.Kind() == reflect.Struct {
						n := v.FieldByName("Name")
						if n.IsValid() {
							text := n.String()
							track := v.FieldByName("Track")
							if track.IsValid() && track.String() != "" {
								text += "（" + track.String() + "）"
							}
							names = append(names, text)
						}
					}
				}
				add(field)
				cell, _ := excelize.CoordinatesToCellName(len(schema)+j+1, i+2)
				book.SetCellStr(sheet, cell, excelSafe(strings.Join(names, "、")))
			}
		}
	}
	buf, err := book.WriteToBuffer()
	if err != nil {
		c.JSON(500, gin.H{"error": "生成文件失败"})
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+kind+`.xlsx"`)
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buf.Bytes())
}
