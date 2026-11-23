package main

import (
	"context"
	"errors"

	"bench/harness"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type store struct{ pool *pgxpool.Pool }

func NewStore(cfg harness.Config) (harness.Store, error) {
	pc, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	pc.MaxConns, pc.MinConns = int32(cfg.PoolSize), int32(cfg.PoolSize)
	pool, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		return nil, err
	}
	return &store{pool}, nil
}

func (s *store) Single(ctx context.Context, id int) (harness.User, error) {
	var u harness.User
	err := s.pool.QueryRow(ctx, harness.SQL("orm_single", "user"), id).Scan(&u.ID, &u.Name, &u.Email, &u.Country, &u.Age)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, harness.ErrNotFound
	}
	return u, err
}

func (s *store) Multiple(ctx context.Context, limit, offset int) ([]harness.User, error) {
	rows, err := s.pool.Query(ctx, harness.SQL("orm_multiple", "users"), limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]harness.User, 0, limit)
	for rows.Next() {
		var u harness.User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Country, &u.Age); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *store) Complex(ctx context.Context, country string, minViews int) ([]harness.ComplexRow, error) {
	rows, err := s.pool.Query(ctx, harness.SQL("orm_complex", "top_posts"), minViews, country, 20)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]harness.ComplexRow, 0, 20)
	for rows.Next() {
		var r harness.ComplexRow
		if err := rows.Scan(&r.PostID, &r.Title, &r.Views, &r.Author, &r.CommentCount); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) Insert(ctx context.Context, u harness.NewUser) (int, error) {
	var id int
	err := s.pool.QueryRow(ctx, harness.SQL("orm_insert", "user"), u.Name, u.Email, u.Country, u.Age).Scan(&id)
	return id, err
}

func (s *store) BulkInsert(ctx context.Context, us []harness.NewUser) (int, error) {
	args := make([]any, 0, len(us)*4)
	for _, u := range us {
		args = append(args, u.Name, u.Email, u.Country, u.Age)
	}
	rows, err := s.pool.Query(ctx, harness.SQL("orm_bulk_insert", "users"), args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
	}
	return n, rows.Err()
}

func (s *store) Update(ctx context.Context, userID int) (int64, error) {
	tag, err := s.pool.Exec(ctx, harness.SQL("orm_update", "bump_views"), userID)
	return tag.RowsAffected(), err
}

func (s *store) Delete(ctx context.Context, id int) (int64, error) {
	tag, err := s.pool.Exec(ctx, harness.SQL("orm_delete", "scratch"), id)
	return tag.RowsAffected(), err
}

func (s *store) Relations(ctx context.Context, userID int) (harness.UserWithPosts, error) {
	var out harness.UserWithPosts
	err := s.pool.QueryRow(ctx, harness.SQL("orm_relations", "user"), userID).Scan(&out.ID, &out.Name, &out.Email, &out.Country, &out.Age)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, harness.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	prows, err := s.pool.Query(ctx, harness.SQL("orm_relations", "posts"), userID)
	if err != nil {
		return out, err
	}
	var ids []any
	byID := map[int]int{}
	for prows.Next() {
		var p harness.Post
		var owner int
		if err := prows.Scan(&p.ID, &owner, &p.Title); err != nil {
			prows.Close()
			return out, err
		}
		p.Comments = []harness.Comment{}
		byID[p.ID] = len(out.Posts)
		out.Posts = append(out.Posts, p)
		ids = append(ids, p.ID)
	}
	prows.Close()
	if err := prows.Err(); err != nil {
		return out, err
	}
	if len(ids) != 10 {
		return out, errors.New("dataset invariant violated: expected 10 posts per user")
	}
	crows, err := s.pool.Query(ctx, harness.SQL("orm_relations", "comments"), ids...)
	if err != nil {
		return out, err
	}
	defer crows.Close()
	for crows.Next() {
		var c harness.Comment
		var postID int
		if err := crows.Scan(&c.ID, &postID, &c.Body); err != nil {
			return out, err
		}
		i := byID[postID]
		out.Posts[i].Comments = append(out.Posts[i].Comments, c)
	}
	return out, crows.Err()
}
