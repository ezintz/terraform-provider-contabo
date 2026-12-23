# Applying this locks out every client that still uses the old secret key.
resource "contabo_object_storage_credential_regeneration" "backup" {
  user_id           = "6cdf5968-f9fe-4192-97c2-f349e813c5e8"
  object_storage_id = "4a6f95be-2ac0-4e3c-8eed-0dc67afed640"
  credential_id     = 12345

  # Change the value to replace the key again.
  triggers = {
    run = "2026-12"
  }
}

output "secret_key" {
  value     = contabo_object_storage_credential_regeneration.backup.secret_key
  sensitive = true
}
