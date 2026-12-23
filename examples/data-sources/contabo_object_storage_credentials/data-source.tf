data "contabo_object_storage_credentials" "backup" {
  user_id           = "6cdf5968-f9fe-4192-97c2-f349e813c5e8"
  object_storage_id = "4a6f95be-2ac0-4e3c-8eed-0dc67afed640"
}

output "access_key" {
  value = data.contabo_object_storage_credentials.backup.object_storage_credentials[0].access_key
}
