# The history of one private network, in December 2026.
data "contabo_private_network_audits" "recent" {
  private_network_id = 12345
  start_date         = "2026-12-01"
  end_date           = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_private_network_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
