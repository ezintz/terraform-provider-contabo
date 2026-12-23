# Who changed one custom image, in December 2026.
data "contabo_image_audits" "recent" {
  image_id   = "9a1b2c3d-0000-4000-8000-000000000001"
  start_date = "2026-12-01"
  end_date   = "2026-12-31"
}

output "who_and_what" {
  value = [for entry in data.contabo_image_audits.recent.entries : "${entry.timestamp} ${entry.username} ${entry.action}"]
}
