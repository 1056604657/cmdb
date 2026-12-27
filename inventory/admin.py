from django import forms
from django.contrib import admin
from django.contrib.admin import AdminSite
from django.contrib.auth.admin import GroupAdmin, UserAdmin
from django.contrib.auth.models import Group, User

from .access import ACTIONS
from .models import Audit, Binding, Role, Scope


class Control(AdminSite):
    site_header = "CMDB · 权限管理"
    site_title = "CMDB"

    def has_permission(self, request):
        return super().has_permission(request) and request.user.is_superuser


site = Control()
site.register(User, UserAdmin)
site.register(Group, GroupAdmin)


class RoleForm(forms.ModelForm):
    actions = forms.MultipleChoiceField(
        label="允许动作",
        choices=[(k, f"{v} · {k}") for k, v in ACTIONS.items()],
        widget=forms.CheckboxSelectMultiple,
    )


@admin.register(Role, site=site)
class RoleAdmin(admin.ModelAdmin):
    form = RoleForm
    list_display = ["name", "actions"]


@admin.register(Scope, site=site)
class ScopeAdmin(admin.ModelAdmin):
    list_display = ["name", "provider", "account", "region", "demo"]

    def get_readonly_fields(self, request, obj=None):
        return ["provider", "account", "region", "demo"] if obj else ["demo"]


@admin.register(Binding, site=site)
class BindingAdmin(admin.ModelAdmin):
    list_display = ["user", "group", "role", "scope", "expires", "deny"]
    list_filter = ["scope", "role", "deny"]


@admin.register(Audit, site=site)
class AuditAdmin(admin.ModelAdmin):
    list_display = ["created", "actor", "action", "target", "allowed"]
    list_filter = ["action", "allowed"]

    def has_add_permission(self, *args):
        return False

    def has_delete_permission(self, *args):
        return False

    def has_change_permission(self, *args):
        return False
