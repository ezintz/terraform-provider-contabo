# The history of one contact handle, in December 2026.
data "contabo_domain_handle_audits" "recent" {
  handle_id  = "12345"
  start_date = "2026-12-01"
  end_date   = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_domain_handle_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
