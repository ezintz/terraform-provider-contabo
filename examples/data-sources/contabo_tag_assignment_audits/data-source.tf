# What one tag was put on and taken off, in December 2026.
data "contabo_tag_assignment_audits" "recent" {
  tag_id     = 12345
  start_date = "2026-12-01"
  end_date   = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_tag_assignment_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
