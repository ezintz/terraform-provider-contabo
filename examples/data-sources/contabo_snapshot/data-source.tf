data "contabo_snapshot" "before_upgrade" {
  instance_id = 12345
  id          = "snap1628603855"
}

output "deleted_by_contabo_on" {
  value = data.contabo_snapshot.before_upgrade.auto_delete_date
}
