package model

import "time"

const (
	Admin       = "ADMIN"
	Agent       = "AGENT"
	TeacherRole = "TEACHER"
	MemberRole  = "MEMBER"
)

type Account struct {
	Base
	Username           string     `json:"username"`
	PasswordHash       string     `json:"-"`
	IdentityType       string     `json:"identityType" gorm:"default:null"`
	IdentityID         *uint      `json:"identityId"`
	Role               string     `json:"role"`
	Enabled            bool       `json:"enabled"`
	MustChangePassword bool       `json:"mustChangePassword"`
	LastLoginAt        *time.Time `json:"lastLoginAt"`
}

func (Account) TableName() string { return "admins" }

type RegistrationCode struct {
	Base
	IdentityType string     `json:"identityType" gorm:"not null;uniqueIndex:registration_identity"`
	IdentityID   uint       `json:"identityId" gorm:"not null;uniqueIndex:registration_identity"`
	Digest       string     `json:"-" gorm:"not null;uniqueIndex"`
	ExpiresAt    time.Time  `json:"expiresAt" gorm:"not null"`
	UsedAt       *time.Time `json:"usedAt"`
	RevokedAt    *time.Time `json:"revokedAt"`
	CreatedBy    uint       `json:"createdBy" gorm:"not null"`
}

type Session struct {
	Digest    string `gorm:"primaryKey"`
	AccountID uint   `gorm:"column:admin_id;index;not null"`
	Expires   int64  `gorm:"index;not null"`
}

type LoginLimit struct {
	Key      string `gorm:"primaryKey"`
	Failures int
	Until    int64 `gorm:"index"`
}

type Audit struct {
	Base
	ActorID  uint   `json:"actorId"`
	Actor    string `json:"actor"`
	Role     string `json:"role"`
	Module   string `json:"module"`
	Action   string `json:"action"`
	ObjectID uint   `json:"objectId"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Count    int    `json:"count"`
	Result   string `json:"result"`
}

type Setting struct {
	Key   string `gorm:"primaryKey"`
	Value string
}
