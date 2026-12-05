package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"lab-manager/internal/model"
	"lab-manager/internal/service"

	"golang.org/x/term"
	"gorm.io/gorm"
)

func migrateAccounts(db *gorm.DB) error { return service.MigrateAccounts(db) }

func validOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.String() == u.Scheme+"://"+u.Host
}

func initializeTerminalAdmin(db *gorm.DB, username string) error {
	return initializeAdmin(db, username, func() ([]byte, error) {
		fmt.Fprint(os.Stderr, "请输入负责人初始密码：")
		password, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return password, err
	}, true)
}

func initializeAdmin(db *gorm.DB, username string, readPassword func() ([]byte, error), explicit bool) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.Account{}).Where("role = ? AND enabled", model.Admin).Count(&count).Error; err != nil {
			return err
		}
		if count == 1 {
			if explicit {
				return errors.New("负责人已初始化")
			}
			return nil
		}
		if count != 0 || readPassword == nil {
			return errors.New("请使用 -init-admin 初始化唯一负责人")
		}
		username = strings.TrimSpace(username)
		if len(username) == 0 || len(username) > 128 {
			return errors.New("负责人用户名必须为 1 至 128 字节")
		}
		password, err := readPassword()
		if err != nil {
			return err
		}
		hash, err := service.PasswordHash(string(password))
		if err != nil {
			return err
		}
		a := model.Account{Username: username, PasswordHash: hash, Role: model.Admin, Enabled: true}
		if err := tx.Create(&a).Error; err != nil {
			return errors.New("无法初始化负责人，请检查用户名是否已被占用")
		}
		return tx.Create(&model.Audit{ActorID: a.ID, Actor: a.Username, Role: a.Role, Module: "accounts", Action: "initialize-admin", ObjectID: a.ID, Result: "success"}).Error
	})
}
