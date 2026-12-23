data "contabo_object_storage_stats" "backup" {
  object_storage_id = "4a6f95be-2ac0-4e3c-8eed-0dc67afed640"
}

check "space_left" {
  assert {
    condition     = data.contabo_object_storage_stats.backup.used_space_percentage < 80
    error_message = "The backup storage is more than 80 % full."
  }
}
