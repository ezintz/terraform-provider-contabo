# What failed on one server since the start of the month.
data "contabo_checks" "failed" {
  object_id           = "23456"
  status              = "failed"
  creation_start_time = "2026-12-01T00:00:00Z"
}

output "problems" {
  value = [for check in data.contabo_checks.failed.checks : "${check.name}: ${check.note}"]
}
