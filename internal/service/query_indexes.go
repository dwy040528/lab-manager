package service

import "gorm.io/gorm"

// Existing relationship primary keys start with the owner ID. These indexes
// cover reverse lookups by the selected related entity.
func MigrateQueryIndexes(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		statements := []string{
			"CREATE INDEX IF NOT EXISTS project_members_by_member ON project_members(member_id, project_id)",
			"CREATE INDEX IF NOT EXISTS project_teachers_by_teacher ON project_teachers(teacher_id, project_id)",
			"CREATE INDEX IF NOT EXISTS project_competitions_by_competition ON project_competitions(competition_id, project_id)",
			"CREATE INDEX IF NOT EXISTS record_members_by_member ON competition_record_members(member_id, competition_record_id)",
			"CREATE INDEX IF NOT EXISTS record_teachers_by_teacher ON competition_record_teachers(teacher_id, competition_record_id)",
			"CREATE INDEX IF NOT EXISTS plans_projects_by_project ON development_plan_projects(project_id, development_plan_id)",
			"CREATE INDEX IF NOT EXISTS plans_competitions_by_competition ON development_plan_competitions(competition_id, development_plan_id)",
			"CREATE INDEX IF NOT EXISTS assets_by_stock_date ON assets(stock_date)",
			"CREATE INDEX IF NOT EXISTS records_by_year ON competition_records(year)",
			"CREATE INDEX IF NOT EXISTS audits_by_created_day ON audits(julianday(created_at))",
		}
		for _, statement := range statements {
			if err := tx.Exec(statement).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
