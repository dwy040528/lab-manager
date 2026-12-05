package main

import (
	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"testing"
)

func accountDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { raw.Close() })
	if err = db.AutoMigrate(&model.Member{}, &model.Teacher{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestMigrationPreservesLegacyAccounts(t *testing.T) {
	db := accountDB(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	if err := db.Exec(`CREATE TABLE admins (id INTEGER PRIMARY KEY, created_at DATETIME, updated_at DATETIME, username TEXT, password_hash TEXT, role TEXT, enabled BOOLEAN, member_id INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO admins(id,username,password_hash,role,enabled) VALUES (1,?,?,?,1)", "admin", string(hash), "DEFAULT_ADMIN").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateAccounts(db); err != nil {
		t.Fatal(err)
	}
	if err := migrateAccounts(db); err != nil {
		t.Fatal(err)
	}
	var account model.Account
	if err := db.First(&account, 1).Error; err != nil {
		t.Fatal(err)
	}
	if account.Role != model.Admin || !account.Enabled || account.IdentityID != nil || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte("old-password")) != nil {
		t.Fatalf("account changed: %+v", account)
	}
	if err := db.Create(&model.Account{Username: "another", PasswordHash: "x", Role: model.Admin, Enabled: true}).Error; err == nil {
		t.Fatal("second admin accepted")
	}
}

func TestInitializeAdminOnce(t *testing.T) {
	db := accountDB(t)
	if err := migrateAccounts(db); err != nil {
		t.Fatal(err)
	}
	read := func() ([]byte, error) { return []byte("long-password"), nil }
	if err := initializeAdmin(db, "admin", read, true); err != nil {
		t.Fatal(err)
	}
	if err := initializeAdmin(db, "second", read, true); err == nil {
		t.Fatal("second initialization accepted")
	}
}
func TestAccountConstraintsRejectInvalidBindings(t *testing.T) {
	db := accountDB(t)
	if err := migrateAccounts(db); err != nil {
		t.Fatal(err)
	}
	member := model.Member{StudentNo: "A001", Name: "Member", Major: "CS"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	first := model.Account{Username: "first", PasswordHash: "hash", Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	for _, account := range []model.Account{
		{Username: "second", PasswordHash: "hash", Role: model.MemberRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true},
		{Username: "bad-role", PasswordHash: "hash", Role: "OWNER", IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true},
		{Username: "bad-type", PasswordHash: "hash", Role: model.TeacherRole, IdentityType: model.MemberRole, IdentityID: &member.ID, Enabled: true},
		{Username: "unbound", PasswordHash: "hash", Role: model.MemberRole, Enabled: true},
	} {
		if err := db.Create(&account).Error; err == nil {
			t.Errorf("invalid account accepted: %+v", account)
		}
	}
}
