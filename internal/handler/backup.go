package handler

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

const backupVersion = 2
const backupLimit = 256 << 20

var backupTables = []string{
	"members", "teachers", "assets", "competitions", "projects", "competition_records", "development_plans",
	"project_members", "project_teachers", "project_competitions", "competition_record_members",
	"competition_record_teachers", "development_plan_projects", "development_plan_competitions", "settings",
	"dictionary_types", "dictionary_items",
}

func openBackup(path string, readOnly bool) (*gorm.DB, func(), error) {
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	file := filepath.ToSlash(path)
	if filepath.VolumeName(path) != "" {
		file = "/" + file
	}
	uri := (&url.URL{Scheme: "file", Path: file, RawQuery: "mode=" + mode + "&_pragma=trusted_schema(0)"}).String()
	db, err := gorm.Open(sqlite.Open(uri), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, func() {}, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, func() {}, err
	}
	sqlDB.SetMaxOpenConns(1)
	return db, func() { _ = sqlDB.Close() }, nil
}

func (s *Server) backup(c *gin.Context) {
	dir, err := os.MkdirTemp("", "lab-backup-")
	if err != nil {
		c.Status(500)
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "lab.db")
	entry := &model.Audit{Module: "database", Action: "backup"}
	backupErr := s.Service.DB.Exec("VACUUM INTO ?", path).Error
	if backupErr == nil {
		backupErr = sanitizeBackup(path)
	}
	err = s.write(c, entry, func(_ *gorm.DB, _ model.Account) error { return backupErr })
	if err != nil {
		securityError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.FileAttachment(path, "lab-backup.db")
}

func sanitizeBackup(path string) error {
	db, closeDB, err := openBackup(path, false)
	if err != nil {
		return err
	}
	defer closeDB()
	for _, table := range []string{"sessions", "login_limits", "audits", "registration_codes", "admins"} {
		if err = db.Exec("DROP TABLE " + table).Error; err != nil {
			return err
		}
	}
	if err = db.Exec("PRAGMA user_version = " + strconv.Itoa(backupVersion)).Error; err != nil {
		return err
	}
	return db.Exec("VACUUM").Error
}

func (s *Server) restore(c *gin.Context) {
	entry := &model.Audit{Module: "database", Action: "restore"}
	source, cleanup, err := prepareRestore(c)
	defer cleanup()
	if err != nil {
		s.auditFailure(c, entry)
		securityError(c, err)
		return
	}
	err = s.write(c, entry, func(tx *gorm.DB, _ model.Account) error {
		if err := restoreTables(tx, source); err != nil {
			return err
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Session{}).Error; err != nil {
			return err
		}
		return tx.Model(&model.RegistrationCode{}).Where("used_at IS NULL AND revoked_at IS NULL").Update("revoked_at", time.Now().UTC()).Error
	})
	if err == nil {
		s.cookie(c, "", -1)
	}
	mutationResult(c, err)
}

func prepareRestore(c *gin.Context) (*gorm.DB, func(), error) {
	noop := func() {}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, backupLimit)
	file, _, err := c.Request.FormFile("file")
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	if err != nil {
		return nil, noop, errors.New("请选择不超过 256 MB 的备份文件")
	}
	defer file.Close()
	if c.PostForm("confirm") != "true" {
		return nil, noop, errors.New("请确认恢复操作")
	}
	if bcrypt.CompareHashAndPassword([]byte(actor(c).PasswordHash), []byte(c.PostForm("password"))) != nil {
		return nil, noop, errPassword
	}
	dir, err := os.MkdirTemp("", "lab-restore-")
	if err != nil {
		return nil, noop, err
	}
	closeDB := noop
	cleanup := func() { closeDB(); _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, "restore.db")
	dest, err := os.Create(path)
	if err != nil {
		return nil, cleanup, err
	}
	_, copyErr := io.Copy(dest, file)
	closeErr := dest.Close()
	if copyErr != nil || closeErr != nil {
		return nil, cleanup, errors.New("读取备份失败")
	}
	source, closeDB, err := openBackup(path, true)
	if err != nil {
		return nil, cleanup, errors.New("备份文件无效")
	}
	if err = validateBackup(source); err != nil {
		return nil, cleanup, err
	}
	return source, cleanup, nil
}

func validateBackup(db *gorm.DB) error {
	var version int
	var integrity string
	if db.Raw("PRAGMA user_version").Scan(&version).Error != nil || (version != 1 && version != backupVersion) ||
		db.Raw("PRAGMA integrity_check(1)").Scan(&integrity).Error != nil || integrity != "ok" {
		return errors.New("备份完整性或版本校验失败")
	}
	return checkForeignKeys(db)
}

func checkForeignKeys(db *gorm.DB) error {
	rows, err := db.Raw("PRAGMA foreign_key_check").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("数据库关联校验失败")
	}
	return rows.Err()
}

func restoreTables(tx, source *gorm.DB) error {
	var version int
	if err := source.Raw("PRAGMA user_version").Scan(&version).Error; err != nil {
		return err
	}
	var linked []model.Member
	if err := tx.Where("id IN (SELECT identity_id FROM admins WHERE identity_type = 'MEMBER' AND identity_id IS NOT NULL)").Find(&linked).Error; err != nil {
		return err
	}
	for _, member := range linked {
		var count int64
		if err := source.Table("members").Where("id = ? AND student_no = ? AND name = ?", member.ID, member.StudentNo, member.Name).Count(&count).Error; err != nil || count != 1 {
			return errors.New("备份中的成员与当前账号关联不符")
		}
	}
	var teachers []model.Teacher
	if err := tx.Where("id IN (SELECT identity_id FROM admins WHERE identity_type = 'TEACHER' AND identity_id IS NOT NULL)").Find(&teachers).Error; err != nil {
		return err
	}
	for _, teacher := range teachers {
		var count int64
		if teacher.StaffNo == nil || source.Table("teachers").Where("id = ? AND staff_no = ? AND name = ?", teacher.ID, *teacher.StaffNo, teacher.Name).Count(&count).Error != nil || count != 1 {
			return errors.New("备份中的教师与当前账号关联不符")
		}
	}
	var enabled []model.Account
	if err := tx.Where("enabled = 1 AND identity_id IS NOT NULL").Find(&enabled).Error; err != nil {
		return err
	}
	for _, account := range enabled {
		table, _ := service.IdentityTable(account.IdentityType)
		if table == "" {
			return errors.New("当前账号身份无效")
		}
		var count int64
		if err := source.Table(table).Where("id = ? AND inactive = 0", *account.IdentityID).Count(&count).Error; err != nil || count != 1 {
			return errors.New("备份将停用当前已启用账号的人员档案")
		}
	}
	if err := tx.Exec("PRAGMA defer_foreign_keys = ON").Error; err != nil {
		return err
	}
	for i := len(backupTables) - 1; i >= 0; i-- {
		table := backupTables[i]
		query := "DELETE FROM " + table
		if table == "members" {
			query += " WHERE id NOT IN (SELECT identity_id FROM admins WHERE identity_type = 'MEMBER' AND identity_id IS NOT NULL)"
		}
		if table == "teachers" {
			query += " WHERE id NOT IN (SELECT identity_id FROM admins WHERE identity_type = 'TEACHER' AND identity_id IS NOT NULL)"
		}
		if err := tx.Exec(query).Error; err != nil {
			return err
		}
	}
	for _, table := range backupTables {
		if version == 1 && (table == "dictionary_types" || table == "dictionary_items") {
			continue
		}
		if err := restoreTable(tx, source, table); err != nil {
			return err
		}
	}
	if version == 1 {
		if err := service.SeedDictionaries(tx); err != nil {
			return err
		}
	}
	if err := service.CheckRestoredDictionaries(tx); err != nil {
		return err
	}
	return checkForeignKeys(tx)
}

func restoreTable(tx, source *gorm.DB, table string) error {
	var dbType string
	if err := source.Raw("SELECT type FROM sqlite_schema WHERE name = ?", table).Scan(&dbType).Error; err != nil || dbType != "table" {
		return errors.New("备份缺少业务表")
	}
	var info []struct{ Name string }
	if err := tx.Raw("PRAGMA table_info(" + table + ")").Scan(&info).Error; err != nil {
		return err
	}
	columns := make([]string, 0, len(info))
	placeholders := make([]string, 0, len(info))
	updates := make([]string, 0, len(info))
	legacyPlan := table == "development_plans" && !source.Migrator().HasColumn(table, "notes")
	for _, field := range info {
		if legacyPlan && field.Name == "notes" {
			continue
		}
		// Column names come from the application's own schema.
		columns = append(columns, field.Name)
		placeholders = append(placeholders, "?")
		if field.Name != "id" {
			updates = append(updates, field.Name+"=excluded."+field.Name)
		}
	}
	fields := strings.Join(columns, ",")
	rows, err := source.Raw("SELECT " + fields + " FROM " + table).Rows()
	if err != nil {
		return errors.New("备份表结构不兼容")
	}
	defer rows.Close()
	insert := "INSERT INTO " + table + " (" + fields + ") VALUES (" + strings.Join(placeholders, ",") + ")"
	if table == "members" || table == "teachers" {
		insert += " ON CONFLICT(id) DO UPDATE SET " + strings.Join(updates, ",")
	}
	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	for rows.Next() {
		if err = rows.Scan(targets...); err != nil {
			return err
		}
		if err = tx.Exec(insert, values...).Error; err != nil {
			return err
		}
	}
	return rows.Err()
}
