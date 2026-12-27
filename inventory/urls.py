from django.contrib.auth.views import LoginView, LogoutView
from django.urls import path

from . import admin, views

urlpatterns = [
    path("admin/", admin.site.urls),
    path(
        "login/",
        LoginView.as_view(template_name="login.html", redirect_authenticated_user=True),
    ),
    path("logout/", LogoutView.as_view()),
    path("", views.index),
    path("v1/me/permissions", views.me),
    path("v1/resources", views.resources),
    path("v1/resources/<uuid:pk>", views.details),
    path("v1/resources/<uuid:pk>/relations", views.relations),
    path("v1/resources/<uuid:pk>/changes", views.changes),
    path("v1/runs", views.runs),
    path("v1/scopes/<int:pk>/replay", views.replay),
]
