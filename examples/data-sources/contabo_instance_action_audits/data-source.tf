# Who started, stopped or restarted one server, in December 2026.
data "contabo_instance_action_audits" "recent" {
  instance_id = 12345
  start_date  = "2026-12-01"
  end_date    = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_instance_action_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
