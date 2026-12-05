package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"lab-manager/internal/handler"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
	webassets "lab-manager/web"
	"log"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	cfg, initAdmin, adminUsername, err := parseStartupConfig(flag.CommandLine, os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(cfg.Database), 0700); err != nil {
		log.Fatal(err)
	}
	dsn := cfg.Database + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.New(log.New(os.Stderr, "", log.LstdFlags), logger.Config{LogLevel: logger.Error, ParameterizedQueries: true})})
	if err != nil {
		log.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err = db.AutoMigrate(&model.Teacher{}, &model.Member{}, &model.Asset{}, &model.Competition{}, &model.Project{}, &model.CompetitionRecord{}, &model.DevelopmentPlan{}); err != nil {
		log.Fatal(err)
	}
	if err = service.MigrateManagementData(db); err != nil {
		log.Fatal(err)
	}
	var members []model.Member
	if err = db.Select("id", "skills").Find(&members).Error; err != nil {
		log.Fatal(err)
	}
	for _, member := range members {
		var oldSkills []string
		if strings.HasPrefix(strings.TrimSpace(member.Skills), "[") && json.Unmarshal([]byte(member.Skills), &oldSkills) == nil {
			if err = db.Model(&model.Member{}).Where("id = ?", member.ID).Update("skills", strings.Join(oldSkills, "、")).Error; err != nil {
				log.Fatal(fmt.Errorf("迁移成员技能文本失败: %w", err))
			}
		}
	}
	if err = migrateAccounts(db); err != nil {
		log.Fatal(err)
	}
	if err = service.MigrateDictionaries(db); err != nil {
		log.Fatal(fmt.Errorf("迁移数据字典失败: %w", err))
	}
	if err = service.MigrateQueryIndexes(db); err != nil {
		log.Fatal(fmt.Errorf("迁移查询索引失败: %w", err))
	}
	if initAdmin {
		if err = initializeTerminalAdmin(db, adminUsername); err != nil {
			log.Fatal(err)
		}
		log.Print("负责人初始化完成")
		return
	}
	if err = initializeAdmin(db, "", nil, false); err != nil {
		log.Fatal(err)
	}
	server := handler.New(db)
	server.PublicOrigin = cfg.PublicOrigin
	server.TrustedProxies = cfg.TrustedProxies
	log.Printf("服务监听 %s", cfg.Address)
	if err = server.Routes(webassets.Files()).Run(cfg.Address); err != nil {
		log.Fatal(err)
	}
}
