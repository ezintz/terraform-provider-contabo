resource "contabo_object_storage_bucket" "backup" {
  name              = "backup"
  object_storage_id = contabo_object_storage.backup.id
}
