from django.urls import path
from . import views
urlpatterns = [
 path(r"", views.index), path(r"user/<int:id>", views.get_user), path(r"user", views.create_user),
 path(r"bench/plaintext", views.plaintext), path(r"bench/json", views.json_echo),
 path(r"bench/query", views.query), path(r"bench/path/<str:id>", views.path_param),
 path(r"bench/cached/plaintext", views.cached_plaintext), path(r"bench/cached/query", views.cached_query),
]
