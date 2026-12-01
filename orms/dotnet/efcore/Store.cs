// EF Core data-access layer for the bench contract: one DbContext per operation (EF contexts are
// not thread-safe; the direct driver calls from several threads), LINQ queries for
// single/multiple/relations, ExecuteUpdate/ExecuteDelete for the write endpoints, and the
// canonical SQL through FromSqlRaw/ExecuteSqlRaw where EF cannot produce the canonical statement.
using Microsoft.EntityFrameworkCore;

public class Store : IStore
{
    private readonly DbContextOptions<BenchContext> _options;

    public static IStore Create(StoreConfig cfg)
    {
        var options = new DbContextOptionsBuilder<BenchContext>()
            .UseNpgsql(cfg.ConnectionString())
            .Options;
        return new Store(options);
    }

    private Store(DbContextOptions<BenchContext> options) { _options = options; }

    public User? Single(int id)
    {
        using var db = new BenchContext(_options);
        // No FirstOrDefault: it would append LIMIT 1 to the canonical single-row SELECT.
        return db.Users.AsNoTracking().Where(u => u.Id == id).ToList()
            .Select(ToUser).FirstOrDefault();
    }

    public List<User> Multiple(int limit, int offset)
    {
        using var db = new BenchContext(_options);
        return db.Users.AsNoTracking()
            .OrderBy(u => u.Id).Skip(offset).Take(limit).ToList()
            .Select(ToUser).ToList();
    }

    public List<ComplexRow> Complex(string country, int minViews)
    {
        using var db = new BenchContext(_options);
        // The canonical SQL, through EF's raw facility with positional parameters.
        return db.Set<ComplexRow>()
            .FromSqlRaw(CanonicalSql.Positional(CanonicalSql.Sql("orm_complex", "top_posts")),
                        minViews, country, 20)
            .AsNoTracking().ToList();
    }

    public int Insert(NewUser u)
    {
        using var db = new BenchContext(_options);
        var row = new UserRow { Name = u.name, Email = u.email, Country = u.country, Age = u.age };
        db.Users.Add(row); // the generated id comes back through INSERT ... RETURNING id
        db.SaveChanges();
        return row.Id;
    }

    public int BulkInsert(List<NewUser> users)
    {
        using var db = new BenchContext(_options);
        // EF persists a range as N single-row INSERTs, not the canonical one multi-row statement.
        return db.Database.ExecuteSqlRaw(
            CanonicalSql.Positional(CanonicalSql.Sql("orm_bulk_insert", "users")),
            users.SelectMany(u => new object[] { u.name, u.email, u.country, u.age }).ToArray());
    }

    public long Update(int userId)
    {
        using var db = new BenchContext(_options);
        return db.Posts.Where(p => p.UserId == userId)
            .ExecuteUpdate(s => s.SetProperty(p => p.Views, p => p.Views + 1));
    }

    public long Delete(int id)
    {
        using var db = new BenchContext(_options);
        return db.Scratch.Where(s => s.Id == id).ExecuteDelete();
    }

    public UserWithPosts? Relations(int userId)
    {
        using var db = new BenchContext(_options);
        var user = db.Users.AsNoTracking().Where(u => u.Id == userId).ToList()
            .Select(ToUser).FirstOrDefault();
        if (user is null) { return null; }
        var posts = db.Posts.AsNoTracking()
            .Where(p => p.UserId == userId).OrderBy(p => p.Id)
            .Select(p => new { p.Id, p.Title }).ToList();
        var ids = posts.Select(p => p.Id).ToList();
        var comments = db.Comments.AsNoTracking()
            .Where(c => ids.Contains(c.PostId)).OrderBy(c => c.Id)
            .Select(c => new { c.Id, c.PostId, c.Body }).ToList();
        var perPost = comments.ToLookup(c => c.PostId);
        var out_ = new UserWithPosts
        {
            id = user.id, name = user.name, email = user.email, country = user.country, age = user.age
        };
        foreach (var p in posts)
        {
            var hp = new Post(p.Id, p.Title, perPost[p.Id].Select(c => new Comment(c.Id, c.Body)).ToList());
            out_.posts.Add(hp);
        }
        return out_;
    }

    private static User ToUser(UserRow u) => new User(u.Id, u.Name, u.Email, u.Country, u.Age);
}

public sealed class BenchContext : DbContext
{
    public BenchContext(DbContextOptions<BenchContext> options) : base(options) { }

    public DbSet<UserRow> Users => Set<UserRow>();
    public DbSet<PostRow> Posts => Set<PostRow>();
    public DbSet<CommentRow> Comments => Set<CommentRow>();
    public DbSet<ScratchRow> Scratch => Set<ScratchRow>();

    protected override void OnModelCreating(ModelBuilder modelBuilder)
    {
        // Explicit lowercase column names: EF's default would quote the PascalCase property names
        // and the audit fingerprints the SELECT column list. Column order follows the properties.
        modelBuilder.Entity<UserRow>(e =>
        {
            e.ToTable("users");
            e.Property(u => u.Id).HasColumnName("id");
            e.Property(u => u.Name).HasColumnName("name");
            e.Property(u => u.Email).HasColumnName("email");
            e.Property(u => u.Country).HasColumnName("country");
            e.Property(u => u.Age).HasColumnName("age");
        });
        modelBuilder.Entity<PostRow>(e =>
        {
            e.ToTable("posts");
            e.Property(p => p.Id).HasColumnName("id");
            e.Property(p => p.UserId).HasColumnName("user_id");
            e.Property(p => p.Title).HasColumnName("title");
            e.Property(p => p.Views).HasColumnName("views");
        });
        modelBuilder.Entity<CommentRow>(e =>
        {
            e.ToTable("comments");
            e.Property(c => c.Id).HasColumnName("id");
            e.Property(c => c.PostId).HasColumnName("post_id");
            e.Property(c => c.Body).HasColumnName("body");
        });
        modelBuilder.Entity<ScratchRow>(e =>
        {
            e.ToTable("scratch");
            e.Property(s => s.Id).HasColumnName("id");
            e.Property(s => s.Payload).HasColumnName("payload");
        });
        // Keyless projection for the canonical raw SQL of orm_complex.
        modelBuilder.Entity<ComplexRow>(e =>
        {
            e.HasNoKey();
            e.ToTable((string?)null);
            e.Property(r => r.id).HasColumnName("id");
            e.Property(r => r.title).HasColumnName("title");
            e.Property(r => r.views).HasColumnName("views");
            e.Property(r => r.author).HasColumnName("author");
            e.Property(r => r.comment_count).HasColumnName("comment_count");
        });
    }
}

public sealed class UserRow
{
    public int Id { get; set; }
    public string Name { get; set; } = "";
    public string Email { get; set; } = "";
    public string Country { get; set; } = "";
    public int Age { get; set; }
}

public sealed class PostRow
{
    public int Id { get; set; }
    public int UserId { get; set; }
    public string Title { get; set; } = "";
    public int Views { get; set; }
}

public sealed class CommentRow
{
    public int Id { get; set; }
    public int PostId { get; set; }
    public string Body { get; set; } = "";
}

public sealed class ScratchRow
{
    public int Id { get; set; }
    public string Payload { get; set; } = "";
}
