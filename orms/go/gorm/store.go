package main

import (
	"context"

	"bench/harness"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Models map only the columns the canonical queries use; created_at etc. stay at their DB defaults.
type userRow struct {
	ID      int `gorm:"primaryKey"`
	Name    string
	Email   string
	Country string
	Age     int
}

func (userRow) TableName() string { return "users" }

type postRow struct {
	ID     int `gorm:"primaryKey"`
	UserID int
	Title  string
	Views  int
}

func (postRow) TableName() string { return "posts" }

type commentRow struct {
	ID     int `gorm:"primaryKey"`
	PostID int
	Body   string
}

func (commentRow) TableName() string { return "comments" }

type scratchRow struct {
	ID      int `gorm:"primaryKey;autoIncrement:false"`
	Payload string
}

func (scratchRow) TableName() string { return "scratch" }

// Association graph used by Preload.
type userGraph struct {
	ID      int `gorm:"primaryKey"`
	Name    string
	Email   string
	Country string
	Age     int
	Posts   []postGraph `gorm:"foreignKey:UserID"`
}

func (userGraph) TableName() string { return "users" }

type postGraph struct {
	ID       int `gorm:"primaryKey"`
	UserID   int
	Title    string
	Comments []commentRow `gorm:"foreignKey:PostID"`
}

func (postGraph) TableName() string { return "posts" }

type complexRow struct {
	ID           int
	Title        string
	Views        int
	Author       string
	CommentCount int
}

type store struct{ db *gorm.DB }

var userCols = []string{"id", "name", "email", "country", "age"}

func NewStore(cfg harness.Config) (harness.Store, error) {
	db, err := gorm.Open(postgres.Open(cfg.DatabaseURL), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(cfg.PoolSize)
	sqlDB.SetMaxIdleConns(cfg.PoolSize)
	sqlDB.SetConnMaxLifetime(0)
	return &store{db}, nil
}

func toUser(r userRow) harness.User {
	return harness.User{ID: r.ID, Name: r.Name, Email: r.Email, Country: r.Country, Age: r.Age}
}

func (s *store) Single(ctx context.Context, id int) (harness.User, error) {
	var r userRow
	res := s.db.WithContext(ctx).Select(userCols).Find(&r, id)
	if res.Error != nil {
		return harness.User{}, res.Error
	}
	if res.RowsAffected == 0 {
		return harness.User{}, harness.ErrNotFound
	}
	return toUser(r), nil
}

func (s *store) Multiple(ctx context.Context, limit, offset int) ([]harness.User, error) {
	var rows []userRow
	if err := s.db.WithContext(ctx).Select(userCols).Order("id").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]harness.User, len(rows))
	for i, r := range rows {
		out[i] = toUser(r)
	}
	return out, nil
}

func (s *store) Complex(ctx context.Context, country string, minViews int) ([]harness.ComplexRow, error) {
	var rows []complexRow
	sql := harness.QMarks(harness.SQL("orm_complex", "top_posts"))
	if err := s.db.WithContext(ctx).Raw(sql, minViews, country, 20).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]harness.ComplexRow, len(rows))
	for i, r := range rows {
		out[i] = harness.ComplexRow{PostID: r.ID, Title: r.Title, Views: r.Views, Author: r.Author, CommentCount: r.CommentCount}
	}
	return out, nil
}

func (s *store) Insert(ctx context.Context, u harness.NewUser) (int, error) {
	r := userRow{Name: u.Name, Email: u.Email, Country: u.Country, Age: u.Age}
	if err := s.db.WithContext(ctx).Create(&r).Error; err != nil {
		return 0, err
	}
	return r.ID, nil
}

func (s *store) BulkInsert(ctx context.Context, us []harness.NewUser) (int, error) {
	rows := make([]userRow, len(us))
	for i, u := range us {
		rows[i] = userRow{Name: u.Name, Email: u.Email, Country: u.Country, Age: u.Age}
	}
	res := s.db.WithContext(ctx).Create(&rows)
	return int(res.RowsAffected), res.Error
}

func (s *store) Update(ctx context.Context, userID int) (int64, error) {
	res := s.db.WithContext(ctx).Model(&postRow{}).Where("user_id = ?", userID).UpdateColumn("views", gorm.Expr("views + 1"))
	return res.RowsAffected, res.Error
}

func (s *store) Delete(ctx context.Context, id int) (int64, error) {
	res := s.db.WithContext(ctx).Delete(&scratchRow{}, id)
	return res.RowsAffected, res.Error
}

func (s *store) Relations(ctx context.Context, userID int) (harness.UserWithPosts, error) {
	var u userGraph
	res := s.db.WithContext(ctx).
		Select(userCols).
		Preload("Posts", func(tx *gorm.DB) *gorm.DB { return tx.Select("id", "user_id", "title").Order("id") }).
		Preload("Posts.Comments", func(tx *gorm.DB) *gorm.DB { return tx.Select("id", "post_id", "body").Order("id") }).
		Find(&u, userID)
	if res.Error != nil {
		return harness.UserWithPosts{}, res.Error
	}
	if res.RowsAffected == 0 {
		return harness.UserWithPosts{}, harness.ErrNotFound
	}
	out := harness.UserWithPosts{User: harness.User{ID: u.ID, Name: u.Name, Email: u.Email, Country: u.Country, Age: u.Age}}
	for _, p := range u.Posts {
		hp := harness.Post{ID: p.ID, Title: p.Title, Comments: make([]harness.Comment, 0, len(p.Comments))}
		for _, c := range p.Comments {
			hp.Comments = append(hp.Comments, harness.Comment{ID: c.ID, Body: c.Body})
		}
		out.Posts = append(out.Posts, hp)
	}
	return out, nil
}
