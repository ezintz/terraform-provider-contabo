# The history of one domain registration, in December 2026.
data "contabo_domain_audits" "recent" {
  domain     = "example.com"
  start_date = "2026-12-01"
  end_date   = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_domain_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
