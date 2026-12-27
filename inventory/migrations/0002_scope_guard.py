from django.db import migrations


def guard(apps, schema_editor):
    if schema_editor.connection.vendor == "postgresql":
        for side in ("src", "dst"):
            schema_editor.execute(f"""ALTER TABLE inventory_edge ADD CONSTRAINT same_scope_{side}
                FOREIGN KEY (scope_id,{side}_id) REFERENCES inventory_resource(scope_id,id)""")


def unguard(apps, schema_editor):
    if schema_editor.connection.vendor == "postgresql":
        for side in ("src", "dst"):
            schema_editor.execute(
                f"ALTER TABLE inventory_edge DROP CONSTRAINT same_scope_{side}"
            )


class Migration(migrations.Migration):
    dependencies = [("inventory", "0001_initial")]
    operations = [migrations.RunPython(guard, unguard)]
