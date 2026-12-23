# Only the checks that need attention.
data "contabo_check_collection" "all" {
  id                     = 12345
  exclude_check_statuses = ["successful", "skipped"]
}

output "problems" {
  value = { for check in data.contabo_check_collection.all.checks : check.name => check.note }
}
