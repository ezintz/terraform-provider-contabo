data "contabo_snapshots" "server" {
  instance_id = 12345
}

output "snapshot_ids" {
  value = data.contabo_snapshots.server.snapshots[*].id
}
