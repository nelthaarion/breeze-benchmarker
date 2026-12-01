"""SQLAlchemy ORM data-access layer for the bench contract.

create({"url": ..., "poolSize": ...}) builds one engine whose pool is exactly the platform
pool size (no overflow), and the methods run the canonical queries through SQLAlchemy 2.0:
selects through the ORM's query API (session.scalars), writes through Core-style
insert/update/delete against the mapped classes. Only the correlated-subquery join runs
through text() with the canonical SQL (declared under raw_sql).
"""
from sqlalchemy import delete, insert, literal_column, select, text, update
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column, sessionmaker


class Base(DeclarativeBase):
    pass


class User(Base):
    # Column order matters: the audit fingerprints the SELECT column list.
    __tablename__ = "users"
    id: Mapped[int] = mapped_column(primary_key=True)
    name: Mapped[str]
    email: Mapped[str]
    country: Mapped[str]
    age: Mapped[int]


class Post(Base):
    __tablename__ = "posts"
    id: Mapped[int] = mapped_column(primary_key=True)
    user_id: Mapped[int]
    title: Mapped[str]
    views: Mapped[int]


class Comment(Base):
    __tablename__ = "comments"
    id: Mapped[int] = mapped_column(primary_key=True)
    post_id: Mapped[int]
    body: Mapped[str]


class Scratch(Base):
    __tablename__ = "scratch"
    id: Mapped[int] = mapped_column(primary_key=True)
    payload: Mapped[str]


def create(cfg):
    engine = create_engine_with(cfg)
    sessions = sessionmaker(bind=engine, expire_on_commit=False)

    def user_dict(u):
        return {"id": u.id, "name": u.name, "email": u.email, "country": u.country, "age": u.age}

    def single(id_):
        with sessions() as s:
            row = s.execute(select(User).where(User.id == id_)).scalars().first()
            return user_dict(row) if row is not None else None

    def multiple(limit, offset):
        with sessions() as s:
            rows = s.scalars(select(User).order_by(User.id).limit(limit).offset(offset)).all()
            return [user_dict(u) for u in rows]

    def complex(country, min_views):
        # The canonical SQL, through SQLAlchemy's text() with named placeholders.
        stmt = text(named_sql("orm_complex", "top_posts"))
        with sessions() as s:
            rows = s.execute(stmt, {"p1": min_views, "p2": country, "p3": 20}).mappings().all()
            return [{"id": r["id"], "title": r["title"], "views": r["views"],
                     "author": r["author"], "comment_count": int(r["comment_count"])} for r in rows]

    def insert(u):
        stmt = insert(User).values(name=u["name"], email=u["email"], country=u["country"], age=u["age"]).returning(User.id)
        with sessions() as s:
            new_id = s.execute(stmt).scalar_one()
            s.commit()
            return new_id

    def bulk_insert(users):
        stmt = insert(User).values([
            {"name": u["name"], "email": u["email"], "country": u["country"], "age": u["age"]}
            for u in users]).returning(User.id)
        with sessions() as s:
            ids = s.execute(stmt).scalars().all()
            s.commit()
            return len(ids)

    def update(user_id):
        stmt = update(Post).where(Post.user_id == user_id).values(views=literal_column("views + 1"))
        with sessions() as s:
            affected = s.execute(stmt).rowcount
            s.commit()
            return affected

    def remove(id_):
        stmt = delete(Scratch).where(Scratch.id == id_)
        with sessions() as s:
            affected = s.execute(stmt).rowcount
            s.commit()
            return affected

    def relations(user_id):
        with sessions() as s:
            user = s.execute(select(User).where(User.id == user_id)).scalars().first()
            if user is None:
                return None
            posts = s.execute(select(Post.id, Post.user_id, Post.title)
                               .where(Post.user_id == user_id).order_by(Post.id)).all()
            ids = [p.id for p in posts]
            comments = s.execute(select(Comment.id, Comment.post_id, Comment.body)
                                 .where(Comment.post_id.in_(ids)).order_by(Comment.id)).all() if ids else []
            per_post = {}
            for c in comments:
                per_post.setdefault(c.post_id, []).append({"id": c.id, "body": c.body})
            return {"id": user.id, "name": user.name, "email": user.email, "country": user.country,
                    "age": user.age,
                    "posts": [{"id": p.id, "title": p.title, "comments": per_post.get(p.id, [])}
                              for p in posts]}

    return {"single": single, "multiple": multiple, "complex": complex, "insert": insert,
            "bulk_insert": bulk_insert, "update": update, "remove": remove,
            "relations": relations}


def create_engine_with(cfg):
    from sqlalchemy import create_engine

    return create_engine(cfg["url"], pool_size=cfg["poolSize"], max_overflow=0, pool_pre_ping=False)


def named_sql(endpoint, name):
    """Canonical SQL with $n placeholders rewritten to :pn for text()."""
    from harness import named, sql

    return named(sql(endpoint, name))
