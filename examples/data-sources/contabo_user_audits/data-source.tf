# The history of one user, in December 2026.
data "contabo_user_audits" "recent" {
  user_id    = "6cdf5968-f9fe-4192-97c2-f349e813c5e8"
  start_date = "2026-12-01"
  end_date   = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_user_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
