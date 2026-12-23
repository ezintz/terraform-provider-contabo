# The history of one DNS record, in December 2026.
data "contabo_dns_record_audits" "recent" {
  record_id  = 12345
  start_date = "2026-12-01"
  end_date   = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_dns_record_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
