package model

type DictionaryType struct {
	Code        string `json:"code" gorm:"primaryKey"`
	Name        string `json:"name" gorm:"not null"`
	System      bool   `json:"system" gorm:"not null"`
	Description string `json:"description" gorm:"not null"`
}

type DictionaryItem struct {
	Base
	TypeCode  string         `json:"typeCode" gorm:"not null;uniqueIndex:dictionary_value"`
	Type      DictionaryType `json:"-" gorm:"foreignKey:TypeCode;references:Code;constraint:OnDelete:RESTRICT"`
	Value     string         `json:"value" gorm:"not null;uniqueIndex:dictionary_value"`
	Label     string         `json:"label" gorm:"not null"`
	SortOrder int            `json:"order" gorm:"not null"`
	Enabled   bool           `json:"enabled" gorm:"not null"`
	Note      string         `json:"note" gorm:"not null"`
}
