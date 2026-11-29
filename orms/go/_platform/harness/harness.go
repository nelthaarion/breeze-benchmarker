// Package harness is the HTTP layer shared by every Go ORM. It is platform-owned: it parses the
// request, calls exactly one Store method, and writes the contract's JSON. ORM authors only
// implement Store; they cannot change routes, parsing, serialisation or the server.
package harness

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
)

//go:embed queries.json
var queriesJSON []byte

var queries = func() map[string]map[string]string {
	var f struct {
		Endpoints map[string][]struct {
			Name string `json:"name"`
			SQL  string `json:"sql"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(queriesJSON, &f); err != nil {
		log.Fatalf("harness: queries.json: %v", err)
	}
	out := map[string]map[string]string{}
	for ep, stmts := range f.Endpoints {
		out[ep] = map[string]string{}
		for _, s := range stmts {
			out[ep][s.Name] = s.SQL
		}
	}
	return out
}()

// SQL returns the canonical statement (placeholders $1, $2, ...) of an ORM endpoint. ORMs that
// run a query through their raw-SQL facility must use this text; the engine verifies against
// PostgreSQL that every ORM executes the same queries.
func SQL(endpoint, name string) string {
	s, ok := queries[endpoint][name]
	if !ok {
		panic("harness: unknown canonical query " + endpoint + "/" + name)
	}
	return s
}

var rePlaceholder = regexp.MustCompile(`\$\d+`)

// QMarks rewrites $1, $2, ... to ? for APIs that use question-mark placeholders. Canonical SQL
// uses every parameter once, in order, so the rewrite is lossless.
func QMarks(sql string) string { return rePlaceholder.ReplaceAllString(sql, "?") }

type User struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Country string `json:"country"`
	Age     int    `json:"age"`
}

type NewUser struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Country string `json:"country"`
	Age     int    `json:"age"`
}

type ComplexRow struct {
	PostID       int    `json:"post_id"`
	Title        string `json:"title"`
	Views        int    `json:"views"`
	Author       string `json:"author"`
	CommentCount int    `json:"comment_count"`
}

type Comment struct {
	ID   int    `json:"id"`
	Body string `json:"body"`
}

type Post struct {
	ID       int       `json:"id"`
	Title    string    `json:"title"`
	Comments []Comment `json:"comments"`
}

type UserWithPosts struct {
	User
	Posts []Post `json:"posts"`
}

// ErrNotFound is returned by Single and Relations when the row does not exist.
var ErrNotFound = errors.New("not found")

type Config struct {
	DatabaseURL string
	PoolSize    int // identical for every ORM; use it for the connection pool's max (and min) size
}

// Store is everything an ORM implements. One method call per HTTP request.
type Store interface {
	Single(ctx context.Context, id int) (User, error)
	Multiple(ctx context.Context, limit, offset int) ([]User, error)
	Complex(ctx context.Context, country string, minViews int) ([]ComplexRow, error)
	Insert(ctx context.Context, u NewUser) (int, error)
	BulkInsert(ctx context.Context, us []NewUser) (int, error)
	Update(ctx context.Context, userID int) (int64, error)
	Delete(ctx context.Context, id int) (int64, error)
	Relations(ctx context.Context, userID int) (UserWithPosts, error)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	log.Printf("store error: %v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func intParam(r *http.Request, key string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(key)); err == nil {
		return v
	}
	return def
}

// Run starts the server. open is the ORM's NewStore.
func Run(open func(Config) (Store, error)) {
	pool, _ := strconv.Atoi(os.Getenv("DB_POOL_SIZE"))
	if pool <= 0 {
		pool = 10
	}
	st, err := open(Config{DatabaseURL: os.Getenv("DATABASE_URL"), PoolSize: pool})
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /_bench/run", directHandler(st))

	mux.HandleFunc("GET /orm/single", func(w http.ResponseWriter, r *http.Request) {
		u, err := st.Single(r.Context(), intParam(r, "id", 0))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, u)
	})
	mux.HandleFunc("GET /orm/multiple", func(w http.ResponseWriter, r *http.Request) {
		limit := intParam(r, "limit", 20)
		if limit < 1 || limit > 100 {
			limit = 20
		}
		us, err := st.Multiple(r.Context(), limit, max(intParam(r, "offset", 0), 0))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": us})
	})
	mux.HandleFunc("GET /orm/complex", func(w http.ResponseWriter, r *http.Request) {
		rows, err := st.Complex(r.Context(), r.URL.Query().Get("country"), intParam(r, "min_views", 900))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": rows})
	})
	mux.HandleFunc("POST /orm/insert", func(w http.ResponseWriter, r *http.Request) {
		var in NewUser
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		id, err := st.Insert(r.Context(), in)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 201, map[string]int{"id": id})
	})
	mux.HandleFunc("POST /orm/bulk-insert", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Users []NewUser `json:"users"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		n, err := st.BulkInsert(r.Context(), in.Users)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 201, map[string]int{"inserted": n})
	})
	mux.HandleFunc("PUT /orm/update", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			UserID int `json:"user_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		n, err := st.Update(r.Context(), in.UserID)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]int64{"updated": n})
	})
	mux.HandleFunc("DELETE /orm/delete", func(w http.ResponseWriter, r *http.Request) {
		n, err := st.Delete(r.Context(), intParam(r, "id", 0))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]int64{"deleted": n})
	})
	mux.HandleFunc("GET /orm/relations", func(w http.ResponseWriter, r *http.Request) {
		u, err := st.Relations(r.Context(), intParam(r, "user_id", 0))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, u)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Fatal((&http.Server{Addr: ":" + port, Handler: mux}).ListenAndServe())
}
