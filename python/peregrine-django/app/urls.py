from django.urls import path
from . import views

urlpatterns = [
    path("", views.index),
    path("user/<int:id>", views.get_user),
    path("user", views.create_user),
    path("bench/plaintext", views.plaintext),
    path("bench/json", views.json_echo),
    path("bench/query", views.query),
    path("bench/path/<str:id>", views.path_param),
    path("bench/cached/plaintext", views.cached_plaintext),
    path("bench/cached/query", views.cached_query),
]
