# The history of one DNS zone, in December 2026.
data "contabo_dns_zone_audits" "recent" {
  zone_name  = "example.com"
  start_date = "2026-12-01"
  end_date   = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_dns_zone_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
