// Package spec is the endpoint contract: the 16 routes every implementation must serve, with the
// exact request parameters. For each endpoint it can generate a *random* request together with a
// checker that knows the only correct answer for that request. Randomised inputs (not a fixed
// request) are what defeat canned or cached responses: the answer must be computed per request.
//
// The two cached_* endpoints are the exception that proves the rule: their contract is the same
// computation, served from a bounded server-side cache. The audits still send random inputs, so a
// canned response cannot pass; the load (zrk/lua.go) draws from a small deterministic pool so that
// the measured window is cache hits once the engine's unsampled warm-up has filled them.
package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
)

const (
	SuiteFramework = "framework"
	SuiteORM       = "orm"

	// Users is the number of seeded users (db/init/02-seed.sql).
	Users = 10000
)

var countries = [...]string{"NL", "US", "DE", "FR", "GB"}

// Countries returns the seeded country codes (index = user id % 5).
func Countries() []string { return countries[:] }

type Params struct {
	PayloadValues int // numbers in the POST /json body
}

// Gen produces random inputs. It is seeded by the engine; the system under test never sees the seed.
type Gen struct {
	R        *rand.Rand
	P        Params
	Nonce    string     // unique per use; keeps inserted e-mails unique
	DeleteID func() int // supplies unique, still-existing scratch ids for DELETE (nil = random small ids)
	n        uint64
}

func NewGen(seed int64, p Params, nonce string) *Gen {
	if p.PayloadValues <= 0 {
		p.PayloadValues = 100
	}
	return &Gen{R: rand.New(rand.NewSource(seed)), P: p, Nonce: nonce}
}

func (g *Gen) Int(lo, hi int) int { return lo + g.R.Intn(hi-lo+1) }

const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

func (g *Gen) Str(lo, hi int) string {
	b := make([]byte, g.Int(lo, hi))
	for i := range b {
		b[i] = alphabet[g.R.Intn(len(alphabet))]
	}
	return string(b)
}

func (g *Gen) Uniq() string { g.n++; return g.Nonce + "-" + strconv.FormatUint(g.n, 10) }

type Request struct {
	Method string
	Path   string // includes the query string
	Header http.Header
	Body   []byte
}

type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Case is one concrete request plus the checker for its only correct response.
type Case struct {
	Req   Request
	Check func(Response) error
}

type Endpoint struct {
	ID       string
	Name     string
	Suite    string
	Method   string
	Path     string // fixed: implementations may not rename routes
	Mutating bool   // changes database state
	Static   bool   // every request is identical (plaintext/json)
	New      func(g *Gen) Case
}

func get(path string, check func(Response) error) Case {
	return Case{Req: Request{Method: "GET", Path: path}, Check: check}
}

func jsonReq(method, path string, body []byte) Request {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return Request{Method: method, Path: path, Header: h, Body: body}
}

func wantStatus(r Response, want int) error {
	if r.Status != want {
		return fmt.Errorf("status %d, want %d", r.Status, want)
	}
	return nil
}

func wantCT(r Response, prefix string) error {
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, prefix) {
		return fmt.Errorf("content-type %q, want prefix %q", ct, prefix)
	}
	return nil
}

func decode(r Response, v any) error {
	if err := json.NewDecoder(bytes.NewReader(r.Body)).Decode(v); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func okJSON(r Response, v any) error {
	if err := wantStatus(r, 200); err != nil {
		return err
	}
	if err := wantCT(r, "application/json"); err != nil {
		return err
	}
	return decode(r, v)
}

func created(r Response, v any) error {
	if err := wantStatus(r, 201); err != nil {
		return err
	}
	return decode(r, v)
}

type userJSON struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Country string `json:"country"`
	Age     int    `json:"age"`
}

// check compares against the seeded fixture (mirrors db/init/02-seed.sql).
func (u userJSON) check(id int) error {
	want := userJSON{id, fmt.Sprintf("User %d", id), fmt.Sprintf("user%d@example.com", id), countries[id%5], 18 + id%60}
	if u != want {
		return fmt.Errorf("user mismatch: got %+v, want %+v", u, want)
	}
	return nil
}

// Catalog returns every endpoint of the contract, framework suite first.
func Catalog() []Endpoint {
	return []Endpoint{
		{ID: "plaintext", Name: "Plain text", Suite: SuiteFramework, Method: "GET", Path: "/plaintext", Static: true,
			New: func(g *Gen) Case {
				return get("/plaintext", func(r Response) error {
					if err := wantStatus(r, 200); err != nil {
						return err
					}
					if err := wantCT(r, "text/plain"); err != nil {
						return err
					}
					if got := strings.TrimSpace(string(r.Body)); got != "Hello, World!" {
						return fmt.Errorf("body %q, want %q", got, "Hello, World!")
					}
					return nil
				})
			}},
		{ID: "json", Name: "JSON serialization", Suite: SuiteFramework, Method: "GET", Path: "/json", Static: true,
			New: func(g *Gen) Case {
				return get("/json", func(r Response) error {
					var v struct {
						Message string `json:"message"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.Message != "Hello, World!" {
						return fmt.Errorf("message %q", v.Message)
					}
					return nil
				})
			}},
		{ID: "query", Name: "Query parameters", Suite: SuiteFramework, Method: "GET", Path: "/query",
			New: func(g *Gen) Case {
				name, age := g.Str(8, 24), g.Int(0, 1_000_000_000)
				return get(fmt.Sprintf("/query?name=%s&age=%d", name, age), func(r Response) error {
					var v struct {
						Name string `json:"name"`
						Age  int    `json:"age"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.Name != name || v.Age != age {
						return fmt.Errorf("got %+v, want name=%s age=%d", v, name, age)
					}
					return nil
				})
			}},
		{ID: "route", Name: "Path parameter", Suite: SuiteFramework, Method: "GET", Path: "/route/:id",
			New: func(g *Gen) Case {
				id := g.Int(1, 2147483647)
				return get("/route/"+strconv.Itoa(id), func(r Response) error {
					var v struct {
						ID int `json:"id"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.ID != id {
						return fmt.Errorf("id %d, want %d", v.ID, id)
					}
					return nil
				})
			}},
		{ID: "json_post", Name: "JSON request body", Suite: SuiteFramework, Method: "POST", Path: "/json",
			New: func(g *Gen) Case {
				name, sum := g.Str(4, 12), 0
				values := make([]int, g.P.PayloadValues)
				for i := range values {
					values[i] = g.Int(0, 1_000_000)
					sum += values[i]
				}
				body, _ := json.Marshal(map[string]any{"name": name, "values": values})
				return Case{Req: jsonReq("POST", "/json", body), Check: func(r Response) error {
					var v struct {
						Name  string `json:"name"`
						Count int    `json:"count"`
						Sum   int    `json:"sum"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.Name != name || v.Count != len(values) || v.Sum != sum {
						return fmt.Errorf("got %+v, want name=%s count=%d sum=%d", v, name, len(values), sum)
					}
					return nil
				}}
			}},
		{ID: "headers", Name: "Request/response headers", Suite: SuiteFramework, Method: "GET", Path: "/headers",
			New: func(g *Gen) Case {
				id, name := strconv.Itoa(g.Int(1, 2147483647)), g.Str(4, 12)
				c := get("/headers", func(r Response) error {
					var v struct {
						ID   string `json:"id"`
						Name string `json:"name"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.ID != id || v.Name != name {
						return fmt.Errorf("body %+v, want id=%s name=%s", v, id, name)
					}
					if got := r.Header.Get("X-Echo-Id"); got != id {
						return fmt.Errorf("response header X-Echo-Id %q, want %q", got, id)
					}
					return nil
				})
				c.Req.Header = http.Header{}
				c.Req.Header.Set("X-Bench-Id", id)
				c.Req.Header.Set("X-Bench-Name", name)
				return c
			}},

		{ID: "cached_plaintext", Name: "Cached plaintext", Suite: SuiteFramework, Method: "GET", Path: "/cached-plaintext", Static: true,
			New: func(g *Gen) Case {
				return get("/cached-plaintext", func(r Response) error {
					if err := wantStatus(r, 200); err != nil {
						return err
					}
					if err := wantCT(r, "text/plain"); err != nil {
						return err
					}
					if got := strings.TrimSpace(string(r.Body)); got != "Hello, World!" {
						return fmt.Errorf("body %q, want %q", got, "Hello, World!")
					}
					return nil
				})
			}},
		{ID: "cached_query", Name: "Cached query parameters", Suite: SuiteFramework, Method: "GET", Path: "/cached-query",
			New: func(g *Gen) Case {
				name, age := g.Str(8, 24), g.Int(0, 1_000_000_000)
				return get(fmt.Sprintf("/cached-query?name=%s&age=%d", name, age), func(r Response) error {
					var v struct {
						Name string `json:"name"`
						Age  int    `json:"age"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.Name != name || v.Age != age {
						return fmt.Errorf("got %+v, want name=%s age=%d", v, name, age)
					}
					return nil
				})
			}},

		{ID: "orm_single", Name: "Fetch one record", Suite: SuiteORM, Method: "GET", Path: "/orm/single",
			New: func(g *Gen) Case {
				id := g.Int(1, Users)
				return get(fmt.Sprintf("/orm/single?id=%d", id), func(r Response) error {
					var v userJSON
					if err := okJSON(r, &v); err != nil {
						return err
					}
					return v.check(id)
				})
			}},
		{ID: "orm_multiple", Name: "Fetch multiple records", Suite: SuiteORM, Method: "GET", Path: "/orm/multiple",
			New: func(g *Gen) Case {
				off := g.Int(1, Users-21)
				return get(fmt.Sprintf("/orm/multiple?limit=20&offset=%d", off), func(r Response) error {
					var v struct {
						Items []userJSON `json:"items"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if len(v.Items) != 20 {
						return fmt.Errorf("%d items, want 20", len(v.Items))
					}
					for i, u := range v.Items {
						if err := u.check(off + 1 + i); err != nil {
							return fmt.Errorf("item %d: %w", i, err)
						}
					}
					return nil
				})
			}},
		{ID: "orm_complex", Name: "Join + aggregate", Suite: SuiteORM, Method: "GET", Path: "/orm/complex",
			New: func(g *Gen) Case {
				country, minViews := countries[g.R.Intn(5)], g.Int(800, 950)
				return get(fmt.Sprintf("/orm/complex?country=%s&min_views=%d", country, minViews), func(r Response) error {
					var v struct {
						Items []struct {
							PostID       int    `json:"post_id"`
							Title        string `json:"title"`
							Views        int    `json:"views"`
							Author       string `json:"author"`
							CommentCount int    `json:"comment_count"`
						} `json:"items"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if len(v.Items) != 20 {
						return fmt.Errorf("%d items, want 20", len(v.Items))
					}
					for i, it := range v.Items {
						switch {
						case it.Views < minViews:
							return fmt.Errorf("item %d views %d < %d", i, it.Views, minViews)
						case it.CommentCount != 3:
							return fmt.Errorf("item %d comment_count %d, want 3", i, it.CommentCount)
						case it.Author == "" || it.Title == "":
							return fmt.Errorf("item %d missing author/title", i)
						case i > 0 && it.Views > v.Items[i-1].Views:
							return fmt.Errorf("not ordered by views DESC at %d", i)
						case i > 0 && it.Views == v.Items[i-1].Views && it.PostID < v.Items[i-1].PostID:
							return fmt.Errorf("ties not ordered by id ASC at %d", i)
						}
					}
					return nil
				})
			}},
		{ID: "orm_insert", Name: "Insert a record", Suite: SuiteORM, Method: "POST", Path: "/orm/insert", Mutating: true,
			New: func(g *Gen) Case {
				body := fmt.Sprintf(`{"name":"%s","email":"bench-%s@example.com","country":"%s","age":%d}`,
					g.Str(5, 12), g.Uniq(), countries[g.R.Intn(5)], g.Int(18, 77))
				return Case{Req: jsonReq("POST", "/orm/insert", []byte(body)), Check: func(r Response) error {
					var v struct {
						ID int `json:"id"`
					}
					if err := created(r, &v); err != nil {
						return err
					}
					if v.ID <= Users {
						return fmt.Errorf("new id %d should exceed the seeded ids", v.ID)
					}
					return nil
				}}
			}},
		{ID: "orm_bulk_insert", Name: "Bulk insert (10 rows)", Suite: SuiteORM, Method: "POST", Path: "/orm/bulk-insert", Mutating: true,
			New: func(g *Gen) Case {
				var b strings.Builder
				b.WriteString(`{"users":[`)
				for i := 0; i < 10; i++ {
					if i > 0 {
						b.WriteByte(',')
					}
					fmt.Fprintf(&b, `{"name":"%s","email":"bulk-%s-%d@example.com","country":"%s","age":%d}`,
						g.Str(5, 12), g.Uniq(), i, countries[g.R.Intn(5)], g.Int(18, 77))
				}
				b.WriteString(`]}`)
				return Case{Req: jsonReq("POST", "/orm/bulk-insert", []byte(b.String())), Check: func(r Response) error {
					var v struct {
						Inserted int `json:"inserted"`
					}
					if err := created(r, &v); err != nil {
						return err
					}
					if v.Inserted != 10 {
						return fmt.Errorf("inserted %d, want 10", v.Inserted)
					}
					return nil
				}}
			}},
		{ID: "orm_update", Name: "Update records", Suite: SuiteORM, Method: "PUT", Path: "/orm/update", Mutating: true,
			New: func(g *Gen) Case {
				body := fmt.Sprintf(`{"user_id":%d}`, g.Int(1, Users))
				return Case{Req: jsonReq("PUT", "/orm/update", []byte(body)), Check: func(r Response) error {
					var v struct {
						Updated int `json:"updated"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.Updated != 10 {
						return fmt.Errorf("updated %d, want 10", v.Updated)
					}
					return nil
				}}
			}},
		{ID: "orm_delete", Name: "Delete a record", Suite: SuiteORM, Method: "DELETE", Path: "/orm/delete", Mutating: true,
			New: func(g *Gen) Case {
				id := g.Int(1, 1000)
				if g.DeleteID != nil {
					id = g.DeleteID()
				}
				return Case{Req: Request{Method: "DELETE", Path: fmt.Sprintf("/orm/delete?id=%d", id)}, Check: func(r Response) error {
					var v struct {
						Deleted int `json:"deleted"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.Deleted != 1 {
						return fmt.Errorf("deleted %d, want 1", v.Deleted)
					}
					return nil
				}}
			}},
		{ID: "orm_relations", Name: "Load related entities", Suite: SuiteORM, Method: "GET", Path: "/orm/relations",
			// user -> 10 posts -> 3 comments each
			New: func(g *Gen) Case {
				id := g.Int(1, Users)
				return get(fmt.Sprintf("/orm/relations?user_id=%d", id), func(r Response) error {
					var v struct {
						ID    int    `json:"id"`
						Name  string `json:"name"`
						Posts []struct {
							ID       int    `json:"id"`
							Title    string `json:"title"`
							Comments []struct {
								ID   int    `json:"id"`
								Body string `json:"body"`
							} `json:"comments"`
						} `json:"posts"`
					}
					if err := okJSON(r, &v); err != nil {
						return err
					}
					if v.ID != id || v.Name != fmt.Sprintf("User %d", id) {
						return fmt.Errorf("user %d/%q, want %d", v.ID, v.Name, id)
					}
					if len(v.Posts) != 10 {
						return fmt.Errorf("%d posts, want 10", len(v.Posts))
					}
					for i, po := range v.Posts {
						if len(po.Comments) != 3 {
							return fmt.Errorf("post %d has %d comments, want 3", i, len(po.Comments))
						}
					}
					return nil
				})
			}},
	}
}

// BySuite returns the endpoints of one suite, optionally restricted to the given ids.
func BySuite(suite string, only []string) []Endpoint {
	var out []Endpoint
	for _, e := range Catalog() {
		if e.Suite != suite {
			continue
		}
		if len(only) > 0 {
			found := false
			for _, id := range only {
				found = found || id == e.ID
			}
			if !found {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

// ValidID reports whether id is a known endpoint id.
func ValidID(id string) bool {
	for _, e := range Catalog() {
		if e.ID == id {
			return true
		}
	}
	return false
}
