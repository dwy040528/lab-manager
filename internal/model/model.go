package model

import "time"

type Base struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type Member struct {
	Base
	Inactive   bool     `json:"inactive" gorm:"not null;default:false"`
	StudentNo  string   `json:"studentNo" gorm:"uniqueIndex;not null"`
	Major      string   `json:"major"`
	Name       string   `json:"name"`
	Goals      []string `json:"goals" gorm:"serializer:json"`
	Direction  string   `json:"direction"`
	Skills     string   `json:"skills"`
	Role       string   `json:"role"`
	CustomRole string   `json:"customRole"`
	Notes      string   `json:"notes"`
}
type Teacher struct {
	Base
	StaffNo    *string `json:"staffNo" gorm:"uniqueIndex"`
	Direction  string  `json:"direction"`
	Notes      string  `json:"notes"`
	Inactive   bool    `json:"inactive" gorm:"not null;default:false"`
	Name       string  `json:"name"`
	College    string  `json:"college"`
	Title      string  `json:"title,omitempty"`
	Email      string  `json:"email,omitempty"`
	Phone      string  `json:"phone,omitempty"`
	LabTeacher bool    `json:"labTeacher"`
}
type TeacherReference struct {
	ID   uint   `json:"id,omitempty"`
	Name string `json:"name"`
}

func (TeacherReference) TableName() string { return "teachers" }

type Asset struct {
	Base
	Name      string `json:"name"`
	Model     string `json:"model"`
	Usage     string `json:"usage"`
	Quantity  *int   `json:"quantity"`
	StockDate string `json:"stockDate"`
	Notes     string `json:"notes"`
}
type Competition struct {
	Base
	Track       string   `json:"track" gorm:"uniqueIndex:competition_track"`
	Name        string   `json:"name" gorm:"uniqueIndex:competition_track"`
	Focus       bool     `json:"focus"`
	Level       string   `json:"level"`
	Catalog     string   `json:"catalog"`
	Department  string   `json:"department"`
	Organizer   string   `json:"organizer"`
	Description string   `json:"description"`
	EventTime   string   `json:"eventTime"`
	Preparation string   `json:"preparation"`
	MajorMode   string   `json:"majorMode"`
	Majors      []string `json:"majors" gorm:"serializer:json"`
	Grades      []string `json:"grades" gorm:"serializer:json"`
}
type Project struct {
	Base
	Name                string             `json:"name"`
	LeaderID            uint               `json:"leaderId" gorm:"index;not null"`
	Leader              Member             `json:"leader" gorm:"constraint:OnDelete:RESTRICT"`
	Members             []Member           `json:"members" gorm:"many2many:project_members;"`
	LegacyTeachers      []string           `json:"-" gorm:"column:teachers;serializer:json"`
	Teachers            []TeacherReference `json:"teachers" gorm:"many2many:project_teachers;joinReferences:TeacherID"`
	Natures             []string           `json:"natures" gorm:"serializer:json"`
	Progress            string             `json:"progress"`
	ProgressDescription string             `json:"progressDescription"`
	Software            string             `json:"software"`
	Hardware            string             `json:"hardware"`
	Competitions        []Competition      `json:"competitions" gorm:"many2many:project_competitions;"`
	Repository          string             `json:"repository"`
	Notes               string             `json:"notes"`
}
type CompetitionRecord struct {
	Base
	Year              int                `json:"year"`
	CompetitionID     *uint              `json:"competitionId" gorm:"index"`
	Competition       *Competition       `json:"competition" gorm:"constraint:OnDelete:RESTRICT"`
	CustomCompetition string             `json:"customCompetition"`
	Result            string             `json:"result"`
	Status            string             `json:"status"`
	Members           []Member           `json:"members" gorm:"many2many:competition_record_members;"`
	ProjectMode       string             `json:"projectMode"`
	ProjectID         *uint              `json:"projectId" gorm:"index"`
	Project           *Project           `json:"project" gorm:"constraint:OnDelete:RESTRICT"`
	Teachers          []TeacherReference `json:"teachers" gorm:"many2many:competition_record_teachers;joinReferences:TeacherID"`
	CustomProject     string             `json:"customProject"`
}
type DevelopmentPlan struct {
	Base
	MemberID     uint          `json:"memberId" gorm:"uniqueIndex;not null"`
	Member       Member        `json:"member" gorm:"constraint:OnDelete:RESTRICT"`
	Projects     []Project     `json:"projects" gorm:"many2many:development_plan_projects;"`
	Competitions []Competition `json:"competitions" gorm:"many2many:development_plan_competitions;"`
	Notes        string        `json:"notes"`
}
