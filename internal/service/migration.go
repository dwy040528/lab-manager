package service

import (
	"strings"

	"gorm.io/gorm"
	"lab-manager/internal/model"
)

func MigrateManagementData(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Asset{}).Where("quantity IS NULL").UpdateColumn("quantity", 1).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM project_members WHERE EXISTS (SELECT 1 FROM projects WHERE projects.id = project_members.project_id AND projects.leader_id = project_members.member_id)").Error; err != nil {
			return err
		}

		var projects []model.Project
		if err := tx.Select("id", "teachers").Where("teachers IS NOT NULL").Find(&projects).Error; err != nil {
			return err
		}
		for _, project := range projects {
			seen := map[string]bool{}
			for _, value := range project.LegacyTeachers {
				name := strings.TrimSpace(value)
				if name == "" || seen[name] {
					continue
				}
				seen[name] = true
				var teacher model.Teacher
				if err := tx.Where(model.Teacher{Name: name}).FirstOrCreate(&teacher).Error; err != nil {
					return err
				}
				if err := tx.Model(&project).Omit("Teachers.*").Association("Teachers").Append(&model.TeacherReference{ID: teacher.ID}); err != nil {
					return err
				}
			}
			if err := tx.Model(&project).UpdateColumn("teachers", nil).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
