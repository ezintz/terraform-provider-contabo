# Who changed one firewall, in December 2026.
data "contabo_firewall_audits" "recent" {
  firewall_id = "b943b25a-0000-4000-8000-000000000001"
  start_date  = "2026-12-01"
  end_date    = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_firewall_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
