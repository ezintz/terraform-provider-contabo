data "contabo_api_permissions" "all" {}

output "actions_by_api" {
  value = { for permission in data.contabo_api_permissions.all.api_permissions : permission.api_name => permission.actions }
}
