package main

import (
	"context"
	"errors"

	"bench/harness"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nelthaarion/breezeorm/pgxadapter"
	"github.com/nelthaarion/breezeorm/pkg/dialect"
	"github.com/nelthaarion/breezeorm/pkg/orm"
	"github.com/nelthaarion/breezeorm/pkg/query"
)

// Models map only the columns the canonical queries use; created_at etc. stay at their DB defaults.
type userModel struct {
	ID      int64  `db:"id,pk,autoincrement"`
	Name    string `db:"name"`
	Email   string `db:"email"`
	Country string `db:"country"`
	Age     int64  `db:"age"`
}

func (userModel) TableName() string { return "users" }

type postModel struct {
	ID     int64  `db:"id,pk,autoincrement"`
	UserID int64  `db:"user_id"`
	Title  string `db:"title"`
}

func (postModel) TableName() string { return "posts" }

type commentModel struct {
	ID     int64  `db:"id,pk,autoincrement"`
	PostID int64  `db:"post_id"`
	Body   string `db:"body"`
}

func (commentModel) TableName() string { return "comments" }

type scratchModel struct {
	ID      int64  `db:"id,pk"`
	Payload string `db:"payload"`
}

func (scratchModel) TableName() string { return "scratch" }

type store struct {
	db   *orm.DB
	pool *pgxpool.Pool // the adapter's own pool, used for the statements BreezeORM cannot express natively
}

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
	db := orm.OpenDriver(pgxadapter.Open(pool), dialect.Postgres{})
	return &store{db: db, pool: pool}, nil
}

func eq(col string, v any) query.Expr { return query.Predicate{Column: col, Op: query.OpEq, Value: v} }

func toUser(m userModel) harness.User {
	return harness.User{ID: int(m.ID), Name: m.Name, Email: m.Email, Country: m.Country, Age: int(m.Age)}
}

func (s *store) findUser(ctx context.Context, id int) (harness.User, error) {
	rows, err := orm.Model[userModel](s.db).Where(eq("id", int64(id))).Find(ctx)
	if err != nil {
		return harness.User{}, err
	}
	if len(rows) == 0 {
		return harness.User{}, harness.ErrNotFound
	}
	return toUser(rows[0]), nil
}

func (s *store) Single(ctx context.Context, id int) (harness.User, error) {
	return s.findUser(ctx, id)
}

func (s *store) Multiple(ctx context.Context, limit, offset int) ([]harness.User, error) {
	rows, err := orm.Model[userModel](s.db).
		OrderBy(query.OrderTerm{Column: "id"}).
		Limit(int64(limit)).
		Offset(int64(offset)).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]harness.User, len(rows))
	for i, r := range rows {
		out[i] = toUser(r)
	}
	return out, nil
}

// Complex: the correlated-subquery join is not expressible with the builder, so the canonical SQL goes
// through the adapter's pgx pool (declared under raw_sql).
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
	m := userModel{Name: u.Name, Email: u.Email, Country: u.Country, Age: int64(u.Age)}
	if err := orm.Model[userModel](s.db).Create(ctx, &m); err != nil {
		return 0, err
	}
	return int(m.ID), nil
}

// BulkInsert: CreateBatch issues the multi-row INSERT without RETURNING, so the canonical statement
// (INSERT ... RETURNING id) is executed through the adapter's pgx pool (declared under raw_sql).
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

// Update: the builder only assigns values, it has no column expressions (views = views + 1), so the
// canonical statement runs through the adapter's pgx pool (declared under raw_sql).
func (s *store) Update(ctx context.Context, userID int) (int64, error) {
	tag, err := s.pool.Exec(ctx, harness.SQL("orm_update", "bump_views"), userID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *store) Delete(ctx context.Context, id int) (int64, error) {
	return orm.Model[scratchModel](s.db).Where(eq("id", int64(id))).Delete(ctx)
}

// Relations: three native queries (user, its posts, the comments of those posts), exactly the canonical statements.
func (s *store) Relations(ctx context.Context, userID int) (harness.UserWithPosts, error) {
	var out harness.UserWithPosts
	u, err := s.findUser(ctx, userID)
	if err != nil {
		return out, err
	}
	out.User = u

	posts, err := orm.Model[postModel](s.db).
		Where(eq("user_id", int64(userID))).
		OrderBy(query.OrderTerm{Column: "id"}).
		Find(ctx)
	if err != nil {
		return out, err
	}
	if len(posts) != 10 {
		return out, errors.New("dataset invariant violated: expected 10 posts per user")
	}
	ids := make([]int64, len(posts))
	byID := make(map[int64]int, len(posts))
	out.Posts = make([]harness.Post, len(posts))
	for i, p := range posts {
		ids[i] = p.ID
		byID[p.ID] = i
		out.Posts[i] = harness.Post{ID: int(p.ID), Title: p.Title, Comments: []harness.Comment{}}
	}

	comments, err := orm.Model[commentModel](s.db).
		Where(query.Predicate{Column: "post_id", Op: query.OpIn, Value: ids}).
		OrderBy(query.OrderTerm{Column: "id"}).
		Find(ctx)
	if err != nil {
		return out, err
	}
	for _, c := range comments {
		i := byID[c.PostID]
		out.Posts[i].Comments = append(out.Posts[i].Comments, harness.Comment{ID: int(c.ID), Body: c.Body})
	}
	return out, nil
}
