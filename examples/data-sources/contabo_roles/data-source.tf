# The roles Contabo provides, by name.
data "contabo_roles" "provided" {
  type = "default"
}

output "role_ids" {
  value = { for role in data.contabo_roles.provided.roles : role.name => role.id }
}
