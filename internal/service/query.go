package service

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrQuery = errors.New("查询参数无效，请检查排序、日期范围或筛选值")

type PageQuery struct {
	Page     int    `form:"page" binding:"omitempty,min=1,max=100000"`
	PageSize int    `form:"pageSize" binding:"omitempty,min=1,max=100"`
	Sort     string `form:"sort" binding:"max=40"`
	Order    string `form:"order" binding:"omitempty,oneof=asc desc"`
}

func (p PageQuery) Number() int { return max(p.Page, 1) }

func (p PageQuery) Size() int {
	if p.PageSize == 0 {
		return 20
	}
	return p.PageSize
}

func (p PageQuery) Slice(q *gorm.DB) *gorm.DB {
	return q.Offset((p.Number() - 1) * p.Size()).Limit(p.Size())
}

func (p PageQuery) SortBy(q *gorm.DB, fields map[string]string, id string, defaults ...string) (*gorm.DB, error) {
	if p.Sort == "" {
		if p.Order != "" {
			return nil, ErrQuery
		}
		for _, order := range defaults {
			q = q.Order(order)
		}
		return q, nil
	}
	column, ok := fields[p.Sort]
	if !ok {
		return nil, ErrQuery
	}
	desc := p.Order == "desc"
	q = q.Order(clause.OrderByColumn{Column: clause.Column{Name: column}, Desc: desc})
	if column != id {
		q = q.Order(clause.OrderByColumn{Column: clause.Column{Name: id}, Desc: desc})
	}
	return q, nil
}

var escapeLike = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func QueryPattern(value string) string {
	return "%" + escapeLike.Replace(strings.TrimSpace(value)) + "%"
}

func QueryText(q *gorm.DB, column, value string) *gorm.DB {
	if strings.TrimSpace(value) == "" {
		return q
	}
	return q.Where(column+" LIKE ? ESCAPE '!'", QueryPattern(value))
}

func QuerySet[T string | uint](q *gorm.DB, expression string, values []T) *gorm.DB {
	if len(values) == 0 {
		return q
	}
	return q.Where(expression, values)
}

func QueryBool(q *gorm.DB, expression string, value *bool) *gorm.DB {
	if value == nil {
		return q
	}
	return q.Where(expression, *value)
}

func QueryNumber(q *gorm.DB, column string, minValue, maxValue *int) (*gorm.DB, error) {
	if minValue != nil && maxValue != nil && *minValue > *maxValue {
		return nil, ErrQuery
	}
	if minValue != nil {
		q = q.Where(column+" >= ?", *minValue)
	}
	if maxValue != nil {
		q = q.Where(column+" <= ?", *maxValue)
	}
	return q, nil
}

func QueryDates(q *gorm.DB, column, from, until string, timestamps bool) (*gorm.DB, error) {
	layout := time.DateOnly
	if timestamps {
		layout = time.RFC3339
	}
	var start, end time.Time
	var err error
	if from != "" {
		start, err = time.Parse(layout, from)
		if err != nil {
			return nil, ErrQuery
		}
	}
	if until != "" {
		end, err = time.Parse(layout, until)
		if err != nil {
			return nil, ErrQuery
		}
	}
	if !start.IsZero() && !end.IsZero() && (start.After(end) || timestamps && start.Equal(end)) {
		return nil, ErrQuery
	}
	if timestamps {
		if from != "" {
			q = q.Where("julianday("+column+") >= julianday(?)", start.UTC().Format(time.RFC3339Nano))
		}
		if until != "" {
			q = q.Where("julianday("+column+") < julianday(?)", end.UTC().Format(time.RFC3339Nano))
		}
	} else {
		if from != "" {
			q = q.Where(column+" >= ?", from)
		}
		if until != "" {
			q = q.Where(column+" <= ?", until)
		}
	}
	return q, nil
}

func queryJSONValues(q *gorm.DB, column string, values []string) *gorm.DB {
	return QuerySet(q, "EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid("+column+") THEN "+column+" ELSE '[]' END) AS choice WHERE choice.type = 'text' AND choice.value IN ?)", values)
}
