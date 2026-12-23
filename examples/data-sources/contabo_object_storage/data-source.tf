data "contabo_object_storage" "backup" {
  id = "4a6f95be-2ac0-4e3c-8eed-0dc67afed640"
}

output "s3_endpoint" {
  value = "https://${data.contabo_object_storage.backup.s3_url}"
}
